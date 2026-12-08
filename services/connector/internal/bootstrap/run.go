package bootstrap

import (
	"context"
	"errors"
	"expvar"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	"github.com/TruongHoang2004/Hexta/packages/shared/kafkatransport"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/facebook"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/telegram"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/testplatform"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/secret"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/service"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/transport"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Connector roles (agent conversation migration P10): http serves the webhooks and /internal/*; worker runs the
// inbound relay, the outbound result relay and the outbound intent consumer; publisher consumes publish intents and
// runs publish jobs; all (default) runs everything.
const (
	RoleAll    = "all"
	RoleHTTP   = "http"
	RoleWorker = "worker"
	// RolePublisher results reach Kafka through the worker role's outbound relay.
	RolePublisher = "publisher"
)

// RoleFromEnv reads CONNECTOR_ROLE (empty: all).
func RoleFromEnv() (string, error) {
	switch role := strings.TrimSpace(os.Getenv("CONNECTOR_ROLE")); role {
	case "":
		return RoleAll, nil
	case RoleAll, RoleHTTP, RoleWorker, RolePublisher:
		return role, nil
	default:
		return "", errors.New("CONNECTOR_ROLE must be http, worker, publisher or all")
	}
}

func Run(ctx context.Context) error {
	role, err := RoleFromEnv()
	if err != nil {
		return err
	}
	return RunRole(ctx, role)
}

// RunRole runs the connector in one role until ctx ends.
func RunRole(ctx context.Context, role string) error {
	for _, key := range []string{"CONNECTOR_DATABASE_URL", "KAFKA_BROKERS", "META_APP_ID"} {
		if os.Getenv(key) == "" {
			return errors.New("missing connector configuration")
		}
	}
	// Optional Kafka SASL/TLS from KAFKA_SASL_* and KAFKA_TLS*; unset keeps plaintext.
	security, err := kafkatransport.SecurityFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	kafkaSecurity := kafkatransport.WithSecurity(security)
	read := func(name string) ([]byte, error) { return LoadSecret(os.Getenv, os.ReadFile, name) }
	appSecret, err := read("META_APP_SECRET")
	if err != nil {
		return err
	}
	verify, err := read("META_VERIFY_TOKEN")
	if err != nil {
		return err
	}
	management, err := read("CONNECTOR_MANAGEMENT_TOKEN")
	if err != nil {
		return err
	}
	// 32-byte AES-256-GCM key as 64 hex characters; rotating it requires owners to reconnect Pages.
	keyFile, err := read("CONNECTOR_CREDENTIAL_KEY")
	if err != nil {
		return err
	}
	sealer, err := secret.NewSealer(string(keyFile), 1)
	if err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, os.Getenv("CONNECTOR_DATABASE_URL"))
	if err != nil {
		return errors.New("database unavailable")
	}
	defer pool.Close()
	if pool.Ping(ctx) != nil {
		return errors.New("database unavailable")
	}
	store := &repository.Store{Pool: pool}
	if store.SyncChannels(ctx) != nil {
		return errors.New("channel sync failed; apply connector migrations")
	}
	graph := facebook.NewGraph(os.Getenv("META_GRAPH_URL"), os.Getenv("META_GRAPH_VERSION"), os.Getenv("META_APP_ID"), appSecret)
	bots := telegram.NewBotAPI(os.Getenv("TELEGRAM_API_URL"))
	// The test platform (owner-supplied URLs) is off unless TEST_PLATFORM_ENABLED; off, its routes return 404 and its
	// sends fail as an unavailable platform.
	testPlatform, err := TestPlatformFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	// Adding a platform means adding its plugin here.
	registry, err := plugin.NewRegistry(
		facebook.FacebookPlugin{Graph: graph, App: plugin.App{ID: os.Getenv("META_APP_ID"), Secret: appSecret, VerifyToken: string(verify)}},
		telegram.TelegramPlugin{BotAPI: bots},
		testplatform.Plugin{Client: testPlatform, Disabled: testPlatform == nil},
	)
	if err != nil {
		return err
	}
	// Telegram is enabled by its public HTTPS webhook origin; without it Telegram management returns 503.
	webhookBase := strings.TrimRight(strings.TrimSpace(os.Getenv("TELEGRAM_WEBHOOK_BASE_URL")), "/")
	if webhookBase != "" {
		if u, err := url.Parse(webhookBase); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("invalid telegram webhook base URL")
		}
	}
	// Media is optional: without MEDIA_GRPC_ADDR and MEDIA_INTERNAL_TOKEN no attachment references are stored and
	// messages keep their placeholders.
	mediaConfig, err := LoadMediaConfig(os.Getenv, os.ReadFile)
	if err != nil {
		return err
	}
	inbound := &service.InboundService{Registry: registry, Store: store}
	channels := &service.ChannelService{Store: store, Platforms: registry, Sealer: sealer, KeyVer: sealer.Version, WebhookBase: webhookBase}
	// Facebook customer names are looked up in the inbound relay below, never in the webhook transaction.
	names := &service.SenderNames{Store: store, Sealer: sealer, Lookup: graph}
	// Failure counts by sanitized category only (no PSID, name or token), in the process expvar registry. No
	// listener serves /debug/vars today; the counters are for a future private metrics endpoint or a debugger.
	expvar.Publish("connector_sender_name_failures", &names.Failures)
	var media *service.InboundMedia
	var mediaURLs service.MediaURLs
	if mediaConfig.Enabled {
		client, closeMedia, err := DialMedia(mediaConfig)
		if err != nil {
			return err
		}
		defer closeMedia()
		// Attachment references are sealed with the credential key before storage and opened only in the relay.
		inbound.Sealer, inbound.KeyVersion = sealer, sealer.Version
		media = &service.InboundMedia{Media: client, Sealer: sealer, Store: store, Bot: bots}
		mediaURLs = &service.MediaSendURLs{Media: client}
		// Failure counts by sanitized category only (no URL, file id, file name or token).
		expvar.Publish("connector_inbound_media_failures", &media.Failures)
	}
	sender := &service.OutboundService{Store: store, Senders: registry.Senders(), Media: mediaURLs, Sealer: sealer}
	h := &transport.Handler{Inbound: inbound, Platforms: registry, ManagementToken: string(management), Channels: channels}
	addr := os.Getenv("CONNECTOR_LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8091"
	}
	server := &http.Server{Addr: addr, Handler: h.Routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	brokers := strings.Split(os.Getenv("KAFKA_BROKERS"), ",")
	pub := kafkatransport.NewTopicPublisher(brokers, messaging.MessageReceivedTopic, kafkaSecurity)
	defer pub.Writer.Close()
	publishers := map[string]topicPublisher{}
	for _, topic := range resultTopics {
		p := kafkatransport.NewTopicPublisher(brokers, topic, kafkaSecurity)
		defer p.Writer.Close()
		publishers[topic] = p
	}
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	serveHTTP := role == RoleAll || role == RoleHTTP
	runWorkers := role == RoleAll || role == RoleWorker
	runPublisher := role == RoleAll || role == RolePublisher
	workers := 0
	done := make(chan struct{}, 3+1+publishWorkers)
	if runWorkers {
		workers = 3
		startWorkers(workerCtx, done, store, pub, names, media, publishers, brokers, kafkaSecurity, sender)
	}
	if runPublisher {
		workers += 1 + publishWorkers
		startPublisher(workerCtx, done, brokers, kafkaSecurity, &service.PublishService{Store: store, Platforms: registry, Sealer: sealer, Media: mediaURLs})
	}
	if !serveHTTP {
		<-ctx.Done()
		cancel()
		for i := 0; i < workers; i++ {
			<-done
		}
		return nil
	}
	errch := make(chan error, 1)
	go func() { errch <- server.ListenAndServe() }()
	select {
	case <-ctx.Done():
	case err = <-errch:
	}
	cancel()
	shutdown, stop := context.WithTimeout(context.Background(), 15*time.Second)
	defer stop()
	_ = server.Shutdown(shutdown)
	for i := 0; i < workers; i++ {
		<-done
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// startWorkers runs the inbound relay, the outbound result relay and the outbound intent consumer until ctx ends;
// each signals done when it stops.
func startWorkers(workerCtx context.Context, done chan<- struct{}, store *repository.Store, pub *kafkatransport.Publisher, names *service.SenderNames,
	media *service.InboundMedia, publishers map[string]topicPublisher, brokers []string, kafkaSecurity kafkatransport.Option, sender *service.OutboundService) {
	go func() {
		defer func() { done <- struct{}{} }()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
				// Drain the backlog; wait for the next tick only once it is empty or a publish fails.
				for {
					v, err := store.Claim(workerCtx)
					if err != nil {
						break
					}
					call, stop := context.WithTimeout(workerCtx, 10*time.Second)
					err = service.Publish(call, pub, names, media, v.Payload)
					stop()
					if store.Finish(workerCtx, v, err == nil) != nil || err != nil {
						break
					}
				}
			}
		}
	}()
	go func() {
		defer func() { done <- struct{}{} }()
		relayOutbound(workerCtx, store, publishers)
	}()
	go func() {
		defer func() { done <- struct{}{} }()
		consumeIntents(workerCtx, brokers, "hexta-connector-outbound-v1", delivery.SendRequestedTopic, kafkaSecurity, sender.Handle)
	}()
}

// publishWorkers publish concurrently, so one slow post does not hold the others.
const publishWorkers = 4

// startPublisher consumes publish intents into jobs and runs due jobs; each goroutine signals done when it stops.
func startPublisher(ctx context.Context, done chan<- struct{}, brokers []string, kafkaSecurity kafkatransport.Option, publisher *service.PublishService) {
	go func() {
		defer func() { done <- struct{}{} }()
		consumeIntents(ctx, brokers, "hexta-connector-publisher-v1", publishing.PublishRequestedTopic, kafkaSecurity, publisher.Handle)
	}()
	for range publishWorkers {
		go func() {
			defer func() { done <- struct{}{} }()
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					// A failed step leaves its job to be claimed again after the lease.
					for ctx.Err() == nil {
						if found, err := publisher.RunOne(ctx); !found || err != nil {
							break
						}
					}
				}
			}
		}()
	}
}

// resultTopics are the topics of connector.outbound_events rows.
var resultTopics = []string{delivery.SendCompletedTopic, publishing.PublishCompletedTopic}

// retiredHealthTopic rows were written before that topic was removed; the result row written in the same transaction
// already carries their outcome.
const retiredHealthTopic = "hexta.connector.health.v1"

type topicPublisher interface {
	Publish(ctx context.Context, key string, value []byte) error
}

// publishOutbound sends one result row. A row whose topic this process does not know stays unsent, so a newer
// connector's results survive an older relay during a rollout or rollback.
func publishOutbound(ctx context.Context, publishers map[string]topicPublisher, v repository.LeasedOutbound) error {
	if v.Topic == retiredHealthTopic {
		return nil
	}
	publisher := publishers[v.Topic]
	if publisher == nil {
		return errors.New("no publisher for topic")
	}
	call, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	return publisher.Publish(call, v.Key, v.Payload)
}

// relayOutbound publishes committed result events at least once; API consumers deduplicate by identity.
func relayOutbound(ctx context.Context, store *repository.Store, publishers map[string]topicPublisher) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for {
				v, err := store.ClaimOutbound(ctx)
				if err != nil {
					break
				}
				err = publishOutbound(ctx, publishers, v)
				if store.FinishOutbound(ctx, v, err == nil) != nil || err != nil {
					break
				}
			}
		}
	}
}

// consumeIntents processes one intent at a time and commits its offset only after handle has made it durable.
func consumeIntents(ctx context.Context, brokers []string, group, topic string, kafkaSecurity kafkatransport.Option, handle func(context.Context, []byte) error) {
	reader := kafkatransport.NewTopicReader(brokers, group, topic, kafkaSecurity)
	defer reader.Close()
	for {
		m, err := reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}
		for {
			err = handle(ctx, m.Value)
			if err == nil || errors.Is(err, service.ErrInvalidIntent) {
				break
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
		if reader.CommitMessages(ctx, m) != nil && ctx.Err() != nil {
			return
		}
	}
}

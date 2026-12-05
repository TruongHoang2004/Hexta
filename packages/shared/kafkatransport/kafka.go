// Package kafkatransport provides transport only, without business authority. Topic names come from the event
// contracts in packages/shared/events.
package kafkatransport

import (
	"context"
	"time"

	"github.com/segmentio/kafka-go"
)

// publishBatchTimeout bounds how long a synchronous write waits to fill a batch. kafka-go defaults to 1 s, which
// caps every single-message relay at about one event per second.
const publishBatchTimeout = 5 * time.Millisecond

// readerDialTimeout matches kafka.DefaultDialer, which readers use when no security is configured.
const readerDialTimeout = 10 * time.Second

// Option configures a publisher or reader.
type Option func(*options)

type options struct{ security Security }

// WithSecurity applies SASL and TLS to every connection. Without it, or with the zero Security, connections stay
// plaintext without authentication.
func WithSecurity(security Security) Option {
	return func(o *options) { o.security = security }
}

func applyOptions(opts []Option) options {
	var o options
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	return o
}

func newWriter(brokers []string, topic string, opts []Option) *kafka.Writer {
	w := &kafka.Writer{Addr: kafka.TCP(brokers...), Topic: topic, Balancer: &kafka.Hash{}, RequiredAcks: kafka.RequireAll, Async: false, AllowAutoTopicCreation: false, BatchTimeout: publishBatchTimeout}
	if sec := applyOptions(opts).security; sec.Enabled() {
		// Without security the writer keeps kafka.DefaultTransport, as before.
		w.Transport = &kafka.Transport{SASL: sec.mechanism, TLS: sec.tlsConfig()}
	}
	return w
}

// Publisher writes to one topic.
type Publisher struct{ Writer *kafka.Writer }

// NewTopicPublisher writes synchronously with acks=all; topics must be provisioned, never auto-created.
func NewTopicPublisher(brokers []string, topic string, opts ...Option) *Publisher {
	return &Publisher{newWriter(brokers, topic, opts)}
}
func (p *Publisher) Publish(ctx context.Context, key string, value []byte) error {
	return p.Writer.WriteMessages(ctx, kafka.Message{Key: []byte(key), Value: value})
}

// MultiTopicPublisher writes each message to the topic named per call, with the same guarantees as Publisher.
type MultiTopicPublisher struct{ Writer *kafka.Writer }

func NewMultiTopicPublisher(brokers []string, opts ...Option) *MultiTopicPublisher {
	return &MultiTopicPublisher{newWriter(brokers, "", opts)}
}
func (p *MultiTopicPublisher) PublishTo(ctx context.Context, topic, key string, value []byte) error {
	return p.Writer.WriteMessages(ctx, kafka.Message{Topic: topic, Key: []byte(key), Value: value})
}

// NewTopicReader commits offsets explicitly (CommitInterval 0) after the consumer's durable mutation.
func NewTopicReader(brokers []string, group, topic string, opts ...Option) *kafka.Reader {
	return kafka.NewReader(readerConfig(brokers, group, topic, opts))
}

func readerConfig(brokers []string, group, topic string, opts []Option) kafka.ReaderConfig {
	config := kafka.ReaderConfig{Brokers: brokers, GroupID: group, Topic: topic, CommitInterval: 0, MaxBytes: 2 << 20}
	if sec := applyOptions(opts).security; sec.Enabled() {
		// A nil Dialer makes kafka.NewReader use kafka.DefaultDialer, as before.
		config.Dialer = &kafka.Dialer{Timeout: readerDialTimeout, DualStack: true, SASLMechanism: sec.mechanism, TLS: sec.tlsConfig()}
	}
	return config
}

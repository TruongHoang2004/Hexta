// Command conversation-worker keeps the conversation context's projections on hexta_conversation in step with the
// contexts that own them: bot agents from hexta.bot.events.v1 and connections from hexta.connections.events.v1 (DDD
// plan phase 5). It serves no HTTP and writes no message, turn or outbound row: the conversation write boundary is not
// moved yet. Configuration comes from the environment: CONVERSATION_DATABASE_URL, KAFKA_BROKERS and the optional
// KAFKA_SASL_* / KAFKA_TLS* settings. SIGINT/SIGTERM stop it; a consumer failure exits with code 1.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/TruongHoang2004/Hexta/packages/shared/kafkatransport"
	"github.com/TruongHoang2004/Hexta/services/conversation/internal/consumer"
	"github.com/TruongHoang2004/Hexta/services/conversation/internal/repository"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	dsn := strings.TrimSpace(os.Getenv("CONVERSATION_DATABASE_URL"))
	brokers := strings.TrimSpace(os.Getenv("KAFKA_BROKERS"))
	if dsn == "" || brokers == "" {
		return errors.New("CONVERSATION_DATABASE_URL and KAFKA_BROKERS are required")
	}
	security, err := kafkatransport.SecurityFromEnv(os.Getenv)
	if err != nil {
		return errors.New("invalid Kafka security settings")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return errors.New("cannot connect to the conversation database")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	list := strings.Split(brokers, ",")
	quarantine := consumer.NewQuarantine(db)
	errs := make(chan error, 2)
	go func() { errs <- consumer.RunBotChanged(ctx, list, security, repository.NewBotAgents(db), quarantine) }()
	go func() {
		errs <- consumer.RunConnectionChanged(ctx, list, security, repository.NewConnections(db), quarantine)
	}()
	fmt.Println("Conversation worker started")
	first := <-errs
	stop()
	<-errs
	if ctx.Err() != nil && (first == nil || errors.Is(first, context.Canceled)) {
		return nil
	}
	return errors.New("a consumer stopped; check configuration and infrastructure")
}

// Command messaging-command is the only process that writes conversation tables. It serves the write side (claim,
// assign, handoff, resolve, replies, simulator input, bot proposal send/discard/regenerate), the write boundary the
// ingress worker forwards inbound messages and delivery results to, and the turn expiry job (the bot worker, which
// answers customers, sends through this process's HTTP API). The
// AI knowledge sync job and the Kafka consumers run in the ingress worker (cmd/ingress), which never writes
// conversation tables itself.
// The public API forwards those routes here and keeps serving reads; both share the API database.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/common/log"
	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/bootstrap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/constant"
	"github.com/shopspring/decimal"
	"go.uber.org/fx"
)

const gracefulTimeout = 15 * time.Second

func init() {
	errors.Init(constant.ServiceName, constant.TraceIdName)
	decimal.MarshalJSONWithoutQuotes = true
}

func main() {
	if err := config.LoadConfig(); err != nil {
		fmt.Fprintln(os.Stderr, "Configuration validation failed:", err)
		os.Exit(1)
	}
	if port := config.AppConfig.Messaging.CommandPort; port != "" {
		config.AppConfig.Server.Port = port
	}
	logger := log.GetLogger().GetZap()

	app := fx.New(
		fx.Provide(log.GetLogger().GetZap),
		bootstrap.BuildDatabase(),
		bootstrap.BuildCache(),
		bootstrap.BuildRepository(),
		bootstrap.BuildService(),
		bootstrap.BuildController(),
		bootstrap.BuildValidator(),
		bootstrap.BuildMiddleware(),
		bootstrap.ServerModule,
		bootstrap.MessagingCommandRouterModule,
		// HTTP and the internal AI run completion callback (gRPC); the bot worker answers (P9b).
		bootstrap.BuildRunCallback(),
		// The 24-hour turn expiry job closes turns and cancels undispatched sends, so it runs where writes live.
		bootstrap.BuildTurnExpiry(),
		// The only writer of conversation tables for inbound messages and delivery results (ingress forwards here).
		bootstrap.BuildMessagingWrite(),
	)

	startCtx, cancel := context.WithTimeout(context.Background(), gracefulTimeout)
	defer cancel()
	if err := app.Start(startCtx); err != nil {
		logger.Fatalf(err.Error())
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	stopCtx, stopCancel := context.WithTimeout(context.Background(), gracefulTimeout)
	defer stopCancel()
	if err := app.Stop(stopCtx); err != nil {
		logger.Fatalf(err.Error())
	}
}

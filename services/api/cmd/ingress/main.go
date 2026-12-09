// Command ingress is the API background worker: Kafka consumers (inbound messages, delivery results, conversation
// view), the domain event outbox relay and the AI knowledge sync job. It serves no HTTP and shares the API database,
// but never writes conversation tables: consumed inbound messages and delivery results are forwarded to the messaging
// command process (cmd/messaging-command), the only writer, which also runs the reply router and turn expiry. SIGINT/SIGTERM stop it gracefully; a consumer or startup failure exits with code 1.
package main

import (
	"fmt"
	"os"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/common/log"
	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/bootstrap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/constant"
	"github.com/shopspring/decimal"
	"go.uber.org/fx"
)

func init() {
	apperrors.Init(constant.ServiceName, constant.TraceIdName)
	// Same JSON encoding as the HTTP processes that ran these jobs before.
	decimal.MarshalJSONWithoutQuotes = true
}

func main() {
	if err := config.LoadWorkerConfig(); err != nil {
		fmt.Fprintln(os.Stderr, "Configuration validation failed:", err)
		os.Exit(1)
	}
	fx.New(
		fx.Provide(log.GetLogger().GetZap),
		bootstrap.BuildDatabase(),
		bootstrap.BuildIngressWorker(),
	).Run()
}

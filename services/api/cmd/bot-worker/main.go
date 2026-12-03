// Command bot-worker is the bot runtime (agent conversation migration P8c/P8d). It consumes hexta.agent.events.v1 and
// decides for each customer message on a bot-held conversation: in shadow mode (tenant on bot runtime v1) it only
// records the decision for comparison with the reply router; for tenants on v2 it acts through the bot action
// endpoints of the messaging command process. It serves no HTTP. SIGINT/SIGTERM stop it gracefully.
package main

import (
	"fmt"
	"os"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/common/log"
	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/bootstrap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/constant"
	"go.uber.org/fx"
)

func init() {
	apperrors.Init(constant.ServiceName, constant.TraceIdName)
}

func main() {
	if err := config.LoadWorkerConfig(); err != nil {
		fmt.Fprintln(os.Stderr, "Configuration validation failed:", err)
		os.Exit(1)
	}
	fx.New(
		fx.Provide(log.GetLogger().GetZap),
		bootstrap.BuildDatabase(),
		bootstrap.BuildBotWorker(),
	).Run()
}

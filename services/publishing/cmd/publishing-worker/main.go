// Command publishing-worker sends due posts to the connector and applies the publish results. It serves no HTTP and
// shares the API database; the ingress worker's outbox relay carries its requests to Kafka. SIGINT/SIGTERM stop it
// gracefully.
package main

import (
	"fmt"
	"os"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/common/log"
	"github.com/TruongHoang2004/Hexta/services/publishing/config"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/bootstrap"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/constant"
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
		bootstrap.BuildPublishingWorker(),
	).Run()
}

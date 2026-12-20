// Command publishing-http serves the publishing API of the standalone publishing service: channel groups, posts, the
// media library and captions, on the service's own database. It authenticates the user's JWT statelessly, asks
// core-platform for workspace membership, and keeps its channel read model from hexta.channels.events.v1. Run the
// publishing-worker next to it for dispatch. SIGINT/SIGTERM stop it gracefully.
package main

import (
	"fmt"
	"os"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/common/log"
	"github.com/TruongHoang2004/Hexta/services/publishing/config"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/bootstrap"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/constant"
	"github.com/shopspring/decimal"
	"go.uber.org/fx"
)

func init() {
	apperrors.Init(constant.ServiceName, constant.TraceIdName)
	decimal.MarshalJSONWithoutQuotes = true
}

func main() {
	if err := config.LoadConfig(); err != nil {
		fmt.Fprintln(os.Stderr, "Configuration validation failed:", err)
		os.Exit(1)
	}
	fx.New(
		fx.Provide(log.GetLogger().GetZap),
		bootstrap.BuildDatabase(),
		bootstrap.BuildPublishingHTTP(),
	).Run()
}

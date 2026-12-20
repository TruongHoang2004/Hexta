// Command stats-worker keeps the tenant statistics rollup current (EPIC-012). It reads the conversation tables, writes only
// the stats_* tables and serves no HTTP. Run several instances if you like: one rollup proceeds at a time. SIGINT/SIGTERM
// stop it gracefully.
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
		bootstrap.BuildStatsWorker(),
	).Run()
}

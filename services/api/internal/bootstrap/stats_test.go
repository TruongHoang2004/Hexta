package bootstrap

import (
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func TestStatsComposition(t *testing.T) {
	// The statistics controller resolves through the real graph with the repository bound to StatsStore.
	if err := fx.ValidateApp(BuildService(), BuildRepository(), BuildController(), BuildValidator(), fx.Supply(&gorm.DB{}), fx.Invoke(func(*controller.StatsController) {}), fx.NopLogger); err != nil {
		t.Fatalf("statistics graph is not wired: %v", err)
	}
}

func TestStatsWorkerComposition(t *testing.T) {
	// The standalone worker needs only the database and a logger.
	if err := fx.ValidateApp(BuildStatsWorker(), fx.Supply(&gorm.DB{}, zap.NewNop().Sugar()), fx.NopLogger); err != nil {
		t.Fatalf("stats worker graph is not wired: %v", err)
	}
}

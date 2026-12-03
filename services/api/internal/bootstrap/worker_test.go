package bootstrap

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func TestIngressWorkerComposition(t *testing.T) {
	previous := config.AppConfig
	t.Cleanup(func() { config.AppConfig = previous })
	config.AppConfig = &config.Config{}
	if err := fx.ValidateApp(BuildIngressWorker(), fx.Supply(&gorm.DB{}, zap.NewNop().Sugar()), fx.NopLogger); err != nil {
		t.Fatalf("ingress worker graph is not wired: %v", err)
	}
}

// A consumer failure stops the worker with exit code 1 instead of leaving the other loops running without it.
func TestIngressConsumerFailureShutsDownWorker(t *testing.T) {
	t.Setenv("KAFKA_BROKERS", "")
	app := fx.New(fx.Supply(&gorm.DB{}, zap.NewNop().Sugar()), fx.Invoke(registerIngressConsumers), fx.NopLogger)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case sig := <-app.Wait():
		if sig.ExitCode != 1 {
			t.Fatal("exit code", sig.ExitCode)
		}
	case <-ctx.Done():
		t.Fatal("consumer failure did not shut the worker down")
	}
	if err := app.Stop(ctx); err != nil {
		t.Fatal(err)
	}
}

package bootstrap

import (
	"strings"

	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/telemetry"
	"github.com/TruongHoang2004/Hexta/services/publishing/config"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/constant"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/present/http/middleware"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
	"go.uber.org/zap"
)

func newRouter(logger *zap.SugaredLogger, cfg *config.Config) *gin.Engine {
	r := gin.Default()

	r.Use(cors.New(browserCORSConfig(cfg)))
	r.Use(middleware.Recovery())
	r.Use(otelgin.Middleware(constant.ServiceName))
	// Tracer must follow otelgin so error responses reuse the OpenTelemetry trace ID.
	r.Use(middleware.Tracer())
	r.Use(telemetry.GinMiddleware(logger))

	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	return r
}

// Browser requests use bearer authorization and a workspace header.
func browserCORSConfig(cfg *config.Config) cors.Config {
	result := cors.DefaultConfig()
	result.AllowCredentials = true
	origin := strings.TrimRight(cfg.Server.FrontendURL, "/")
	if origin != "" {
		result.AllowOrigins = []string{origin}
	}
	if !cfg.Server.Production {
		result.AllowOrigins = append(result.AllowOrigins, "http://localhost:3000", "http://127.0.0.1:3000")
	}
	result.AllowHeaders = append(result.AllowHeaders, "Authorization", "X-Tenant-ID", "Idempotency-Key")
	return result
}

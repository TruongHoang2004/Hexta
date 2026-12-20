package bootstrap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/router"
	"go.uber.org/fx"
)

func BuildMiddleware() fx.Option {
	return fx.Provide(
		middleware.NewAuthMiddleware,
		middleware.NewTenantMiddleware,
		middleware.NewBotAuthMiddleware,
		func(m *middleware.AuthMiddleware) router.Authenticator { return m },
		func(m *middleware.TenantMiddleware) router.TenantRequirer { return m },
	)
}

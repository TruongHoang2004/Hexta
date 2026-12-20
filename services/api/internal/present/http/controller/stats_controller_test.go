package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/common"
	applog "github.com/TruongHoang2004/Hexta/services/api/common/log"
	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type statsStoreStub struct {
	filter  types.StatsFilter
	reads   int
	current types.StatsTotals
}

func (s *statsStoreStub) ResolveScope(_ context.Context, _ string, filter types.StatsFilter) (types.StatsScope, *apperrors.Error) {
	s.filter = filter
	return types.StatsScope{BotScoped: filter.BotID != ""}, nil
}
func (s *statsStoreStub) Totals(context.Context, string, types.StatsScope, time.Time, time.Time) (types.StatsTotals, *apperrors.Error) {
	s.reads++
	if s.reads == 1 {
		return s.current, nil
	}
	return types.StatsTotals{}, nil
}
func (s *statsStoreStub) Series(context.Context, string, types.StatsScope, time.Time, time.Time, string, string) ([]types.StatsPoint, *apperrors.Error) {
	return nil, nil
}
func (s *statsStoreStub) OpenConversations(context.Context, string, types.StatsScope) (int64, *apperrors.Error) {
	return 2, nil
}
func (s *statsStoreStub) RolledThrough(context.Context) (*time.Time, *apperrors.Error) {
	through := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	return &through, nil
}

func TestStatsHTTPContract(t *testing.T) {
	previous := config.AppConfig
	if config.AppConfig == nil {
		config.AppConfig = &config.Config{}
	}
	applog.GetLogger()
	t.Cleanup(func() { config.AppConfig = previous })
	gin.SetMode(gin.TestMode)
	stub := &statsStoreStub{current: types.StatsTotals{InboundMessages: 6, FirstResponseMsSum: 9000, FirstResponseCount: 3, AIInputTokens: 100}}
	ctrl := NewStatsController(validator.New(), service.NewStatsService(stub))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(common.SetAuthInfo(c.Request.Context(), &types.AuthInfo{UserID: c.GetHeader("Test-Actor")}))
	})
	router.GET("/tenants/:tenantID/statistics", ctrl.Stats)
	tenant := uuid.NewString()
	get := func(tenantID, query, actor string) *httptest.ResponseRecorder {
		stub.reads = 0
		req := httptest.NewRequest(http.MethodGet, "/tenants/"+tenantID+"/statistics"+query, nil)
		req.Header.Set("Test-Actor", actor)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	for name, tc := range map[string]struct {
		tenant, query, actor string
		status               int
	}{
		"missing actor":         {tenant, "", "", 401},
		"invalid tenant":        {"not-a-uuid", "", "user", 400},
		"date only":             {tenant, "?from=2026-12-01&to=2026-12-02", "user", 400},
		"offsetless timestamp":  {tenant, "?from=2026-12-01T00:00:00&to=2026-12-02T00:00:00", "user", 400},
		"inverted":              {tenant, "?from=2026-12-02T00:00:00Z&to=2026-12-01T00:00:00Z", "user", 400},
		"too long":              {tenant, "?from=2026-01-01T00:00:00Z&to=2026-12-01T00:00:00Z", "user", 400},
		"repeated key":          {tenant, "?bot_id=a&bot_id=b", "user", 400},
		"connection not a uuid": {tenant, "?connection_id=x", "user", 400},
		"bot not a uuid":        {tenant, "?bot_id=x", "user", 400},
		"granularity":           {tenant, "?granularity=week", "user", 400},
		"time zone":             {tenant, "?tz=Mars/Olympus", "user", 400},
		"hourly for a month":    {tenant, "?from=2026-11-01T00:00:00Z&to=2026-12-01T00:00:00Z&granularity=hour", "user", 400},
	} {
		if res := get(tc.tenant, tc.query, tc.actor); res.Code != tc.status {
			t.Fatalf("%s: got %d, want %d: %s", name, res.Code, tc.status, res.Body.String())
		}
	}

	connection, bot := uuid.NewString(), uuid.NewString()
	res := get(tenant, "?from=2026-12-08T00:00:00%2B07:00&to=2026-12-10T00:00:00%2B07:00&connection_id="+connection+"&bot_id="+bot+"&granularity=day&tz=Asia/Ho_Chi_Minh", "user")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, connection, stub.filter.ConnectionID)
	require.Equal(t, bot, stub.filter.BotID)
	var body struct {
		Data struct {
			Filters struct {
				From         string  `json:"from"`
				ConnectionID *string `json:"connection_id"`
				BotID        *string `json:"bot_id"`
				Timezone     string  `json:"timezone"`
			} `json:"filters"`
			Current struct {
				InboundMessages    int64 `json:"inbound_messages"`
				FirstResponseAvgMs int64 `json:"first_response_avg_ms"`
				AIInputTokens      int64 `json:"ai_input_tokens"`
			} `json:"current"`
			Series            []json.RawMessage `json:"series"`
			OpenConversations int64             `json:"open_conversations"`
			BotScoped         bool              `json:"bot_scoped"`
			ComputedThrough   *time.Time        `json:"computed_through"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body))
	data := body.Data
	// 00:00 at +07:00 on the 8th is 17:00 UTC on the 7th.
	require.Equal(t, "2026-12-07T17:00:00Z", data.Filters.From)
	require.Equal(t, connection, *data.Filters.ConnectionID)
	require.Equal(t, bot, *data.Filters.BotID)
	require.Equal(t, "Asia/Ho_Chi_Minh", data.Filters.Timezone)
	require.Equal(t, int64(6), data.Current.InboundMessages)
	require.Equal(t, int64(3000), data.Current.FirstResponseAvgMs)
	require.Equal(t, int64(100), data.Current.AIInputTokens)
	require.Equal(t, int64(2), data.OpenConversations)
	require.True(t, data.BotScoped)
	require.NotNil(t, data.ComputedThrough)
	// Days are zero-filled even when the rollup has no rows, so a chart never receives null.
	require.NotNil(t, data.Series)
	require.Len(t, data.Series, 2, "the 8th and the 9th in Ho Chi Minh City")

	// With no query at all the last seven days are read and no channel or bot is reported.
	res = get(tenant, "", "user")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Contains(t, res.Body.String(), `"connection_id":null`)
	require.Contains(t, res.Body.String(), `"bot_id":null`)
}

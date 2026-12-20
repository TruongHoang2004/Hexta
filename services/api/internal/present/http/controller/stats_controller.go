package controller

import (
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/stats/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
)

type StatsController struct {
	*baseController
	stats *service.StatsService
}

func NewStatsController(validate *validator.Validate, stats *service.StatsService) *StatsController {
	return &StatsController{NewBaseController(validate), stats}
}

// Stats
// @Summary Read the tenant statistics
// @Description Read-only; every tenant member may read it. Figures come from an hourly rollup of messages, conversations and bot replies, so they are as fresh as computed_through says, never live (open_conversations is the one live count). The interval [from, to) is widened to whole UTC hours; it defaults to the last 7 days and may not exceed 93 days (7 days for hourly points). granularity defaults to hour for up to 2 days, else day; day buckets start at local midnight in tz (default UTC). connection_id (a channel connection of the Channels page) and bot_id narrow the read; an ID the tenant does not own gives zero figures. With bot_id only what a bot made is counted (bot_scoped is true): customer messages, conversation counts and customers belong to no bot and read 0. previous is the interval of equal length right before the requested one. The series has one point per bucket, zero where nothing happened.
// @Tags Statistics
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param from query string false "Inclusive lower bound, RFC3339 with offset; default 7 days before to"
// @Param to query string false "Exclusive upper bound, RFC3339 with offset; default now"
// @Param connection_id query string false "Channel connection ID, as listed by GET /connections"
// @Param bot_id query string false "Bot ID, as listed by GET /bots"
// @Param granularity query string false "Series bucket" Enums(hour, day)
// @Param tz query string false "IANA time zone that cuts day buckets, default UTC"
// @Success 200 {object} response.Response[dto.StatsResponse]
// @Failure 400,401,403,404,500 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/statistics [get]
func (ctrl *StatsController) Stats(c *gin.Context) {
	ctx := c.Request.Context()
	if _, err := uuid.Parse(c.Param("tenantID")); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(ctx).SetDetail("invalid resource ID"))
		return
	}
	for _, key := range []string{"from", "to", "connection_id", "bot_id", "granularity", "tz"} {
		if len(c.QueryArray(key)) > 1 {
			ctrl.ErrorData(c, apperrors.ErrBadRequest(ctx).SetDetail("repeated query parameter "+key))
			return
		}
	}
	var query dto.StatsQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(ctx).SetDetail("invalid statistics query"))
		return
	}
	if err := ctrl.ValidateRequest(ctx, &query); err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	filter := types.StatsFilter{ConnectionID: query.ConnectionID, BotID: query.BotID, Granularity: query.Granularity, Timezone: query.Timezone}
	var bad bool
	if filter.From, bad = statsTime(query.From); bad {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(ctx).SetDetail("from must be an RFC3339 timestamp with offset"))
		return
	}
	if filter.To, bad = statsTime(query.To); bad {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(ctx).SetDetail("to must be an RFC3339 timestamp with offset"))
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.stats.Stats(ctx, tenant, actor, filter)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Stats(*result))
}

// statsTime parses an optional RFC3339 instant; an empty value is the zero time, which the service defaults.
func statsTime(value string) (time.Time, bool) {
	if value == "" {
		return time.Time{}, false
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, true
	}
	return parsed, false
}

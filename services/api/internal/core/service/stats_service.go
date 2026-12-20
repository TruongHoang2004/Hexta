package service

import (
	"context"
	"time"
	_ "time/tzdata" // day buckets are validated with the zone database even where the host has none

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// StatsService reads the tenant statistics rollup. Tenant membership is enforced by the route (RequireTenantMember);
// the service still insists on a tenant ID and an authenticated actor and passes the tenant into every query.
type StatsService struct {
	store repository.StatsStore
	now   func() time.Time
}

func NewStatsService(store repository.StatsStore) *StatsService {
	return &StatsService{store: store, now: func() time.Time { return time.Now().UTC() }}
}

// Stats returns the totals of the interval, the same measures for the interval of equal length before it, and a
// zero-filled series by hour or day. The interval is widened to whole UTC hours, the rollup resolution.
func (s *StatsService) Stats(ctx context.Context, tenant, actor string, filter types.StatsFilter) (*types.StatsResult, *apperrors.Error) {
	if actor == "" {
		return nil, apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	filter, location, err := s.normalize(ctx, filter)
	if err != nil {
		return nil, err
	}
	scope, err := s.store.ResolveScope(ctx, tenant, filter)
	if err != nil {
		return nil, err
	}
	result := &types.StatsResult{Filter: filter, BotScoped: scope.BotScoped}
	if result.Current, err = s.store.Totals(ctx, tenant, scope, filter.From, filter.To); err != nil {
		return nil, err
	}
	length := filter.To.Sub(filter.From)
	if result.Previous, err = s.store.Totals(ctx, tenant, scope, filter.From.Add(-length), filter.From); err != nil {
		return nil, err
	}
	points, err := s.store.Series(ctx, tenant, scope, filter.From, filter.To, filter.Granularity, filter.Timezone)
	if err != nil {
		return nil, err
	}
	result.Series = fillBuckets(points, filter, location)
	if result.OpenConversations, err = s.store.OpenConversations(ctx, tenant, scope); err != nil {
		return nil, err
	}
	if result.ComputedThrough, err = s.store.RolledThrough(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

// normalize applies the defaults and bounds and returns the filter in whole UTC hours with its zone.
func (s *StatsService) normalize(ctx context.Context, filter types.StatsFilter) (types.StatsFilter, *time.Location, *apperrors.Error) {
	if filter.Timezone == "" {
		filter.Timezone = "UTC"
	}
	location, err := time.LoadLocation(filter.Timezone)
	if err != nil {
		return filter, nil, apperrors.ErrBadRequest(ctx).SetDetail("tz must be an IANA time zone name")
	}
	if filter.To.IsZero() {
		filter.To = s.now()
	}
	if filter.From.IsZero() {
		filter.From = filter.To.Add(-types.StatsDefaultRange)
	}
	filter.From = filter.From.UTC().Truncate(time.Hour)
	to := filter.To.UTC()
	if filter.To = to.Truncate(time.Hour); filter.To.Before(to) {
		filter.To = filter.To.Add(time.Hour)
	}
	length := filter.To.Sub(filter.From)
	switch {
	case length <= 0:
		return filter, nil, apperrors.ErrBadRequest(ctx).SetDetail("from must be before to")
	case length > types.StatsMaxRange:
		return filter, nil, apperrors.ErrBadRequest(ctx).SetDetail("the interval may not exceed 93 days")
	}
	switch filter.Granularity {
	case "":
		filter.Granularity = types.StatsGranularityDay
		if length <= 2*24*time.Hour {
			filter.Granularity = types.StatsGranularityHour
		}
	case types.StatsGranularityHour:
		if length > types.StatsMaxHourlyRange {
			return filter, nil, apperrors.ErrBadRequest(ctx).SetDetail("hourly points need an interval of at most 7 days")
		}
	case types.StatsGranularityDay:
	default:
		return filter, nil, apperrors.ErrBadRequest(ctx).SetDetail("granularity must be hour or day")
	}
	return filter, location, nil
}

// fillBuckets returns one point per bucket of the interval, a zero point where the rollup has nothing, so a chart has a
// continuous axis. Hour buckets are UTC hours; day buckets start at local midnight and the first and last may be partial.
func fillBuckets(points []types.StatsPoint, filter types.StatsFilter, location *time.Location) []types.StatsPoint {
	found := make(map[int64]types.StatsPoint, len(points))
	for _, point := range points {
		found[point.Bucket.UnixNano()] = point
	}
	var starts []time.Time
	if filter.Granularity == types.StatsGranularityHour {
		for t := filter.From; t.Before(filter.To); t = t.Add(time.Hour) {
			starts = append(starts, t)
		}
	} else {
		local := filter.From.In(location)
		for t := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location); t.Before(filter.To); t = t.AddDate(0, 0, 1) {
			starts = append(starts, t)
		}
	}
	filled := make([]types.StatsPoint, len(starts))
	for i, start := range starts {
		point := found[start.UnixNano()]
		point.Bucket = start
		filled[i] = point
	}
	return filled
}

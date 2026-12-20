package service

import (
	"context"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type statsStoreStub struct {
	scope     types.StatsScope
	points    []types.StatsPoint
	totals    map[time.Time]types.StatsTotals
	through   *time.Time
	ranges    [][2]time.Time
	seriesArg struct {
		from, to          time.Time
		granularity, zone string
	}
}

func (s *statsStoreStub) ResolveScope(context.Context, string, types.StatsFilter) (types.StatsScope, *apperrors.Error) {
	return s.scope, nil
}
func (s *statsStoreStub) Totals(_ context.Context, _ string, _ types.StatsScope, from, to time.Time) (types.StatsTotals, *apperrors.Error) {
	s.ranges = append(s.ranges, [2]time.Time{from, to})
	return s.totals[from], nil
}
func (s *statsStoreStub) Series(_ context.Context, _ string, _ types.StatsScope, from, to time.Time, granularity, zone string) ([]types.StatsPoint, *apperrors.Error) {
	s.seriesArg.from, s.seriesArg.to, s.seriesArg.granularity, s.seriesArg.zone = from, to, granularity, zone
	return s.points, nil
}
func (s *statsStoreStub) OpenConversations(context.Context, string, types.StatsScope) (int64, *apperrors.Error) {
	return 4, nil
}
func (s *statsStoreStub) RolledThrough(context.Context) (*time.Time, *apperrors.Error) {
	return s.through, nil
}

func newStatsService(store *statsStoreStub, now time.Time) *StatsService {
	s := NewStatsService(store)
	s.now = func() time.Time { return now }
	return s
}

var statsNow = time.Date(2026, 12, 10, 14, 25, 0, 0, time.UTC)

func TestStatsRequiresActorAndTenant(t *testing.T) {
	s := newStatsService(&statsStoreStub{}, statsNow)
	_, err := s.Stats(context.Background(), uuid.NewString(), "", types.StatsFilter{})
	require.NotNil(t, err)
	require.Equal(t, 401, err.HTTPStatus)
	_, err = s.Stats(context.Background(), "not-a-uuid", "user", types.StatsFilter{})
	require.NotNil(t, err)
	require.Equal(t, 400, err.HTTPStatus)
}

func TestStatsDefaultsToTheLastSevenDaysByDay(t *testing.T) {
	store := &statsStoreStub{}
	result, err := newStatsService(store, statsNow).Stats(context.Background(), uuid.NewString(), "user", types.StatsFilter{})
	require.Nil(t, err)
	// To is the end of the current hour so the running hour is included; From is seven days before it.
	require.True(t, result.Filter.To.Equal(time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)))
	require.True(t, result.Filter.From.Equal(time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)))
	require.Equal(t, types.StatsGranularityDay, result.Filter.Granularity)
	require.Equal(t, "UTC", result.Filter.Timezone)
	require.Equal(t, int64(4), result.OpenConversations)
}

func TestStatsComparesWithTheIntervalBefore(t *testing.T) {
	from := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	previous := from.Add(-48 * time.Hour)
	store := &statsStoreStub{totals: map[time.Time]types.StatsTotals{from: {InboundMessages: 10}, previous: {InboundMessages: 4}}}
	result, err := newStatsService(store, statsNow).Stats(context.Background(), uuid.NewString(), "user", types.StatsFilter{From: from, To: to})
	require.Nil(t, err)
	require.Equal(t, int64(10), result.Current.InboundMessages)
	require.Equal(t, int64(4), result.Previous.InboundMessages)
	require.Equal(t, [][2]time.Time{{from, to}, {previous, from}}, store.ranges)
	// A range of two days or less defaults to hourly points.
	require.Equal(t, types.StatsGranularityHour, result.Filter.Granularity)
	require.Len(t, result.Series, 48)
}

func TestStatsWidensTheIntervalToWholeHours(t *testing.T) {
	store := &statsStoreStub{}
	filter := types.StatsFilter{From: time.Date(2026, 12, 8, 10, 40, 0, 0, time.UTC), To: time.Date(2026, 12, 8, 12, 5, 0, 0, time.UTC)}
	result, err := newStatsService(store, statsNow).Stats(context.Background(), uuid.NewString(), "user", filter)
	require.Nil(t, err)
	require.True(t, result.Filter.From.Equal(time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)))
	require.True(t, result.Filter.To.Equal(time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)))
	// An offset timestamp is read as the same instant.
	zone := time.FixedZone("x", 7*3600)
	result, err = newStatsService(store, statsNow).Stats(context.Background(), uuid.NewString(), "user", types.StatsFilter{
		From: time.Date(2026, 12, 8, 7, 0, 0, 0, zone), To: time.Date(2026, 12, 8, 9, 0, 0, 0, zone)})
	require.Nil(t, err)
	require.True(t, result.Filter.From.Equal(time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)))
}

func TestStatsRejectsBadIntervals(t *testing.T) {
	s := newStatsService(&statsStoreStub{}, statsNow)
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for name, filter := range map[string]types.StatsFilter{
		"empty":         {From: base, To: base},
		"reversed":      {From: base.Add(time.Hour), To: base},
		"too long":      {From: base, To: base.Add(94 * 24 * time.Hour)},
		"hourly 8 days": {From: base, To: base.Add(8 * 24 * time.Hour), Granularity: types.StatsGranularityHour},
		"granularity":   {From: base, To: base.Add(time.Hour), Granularity: "week"},
		"time zone":     {From: base, To: base.Add(time.Hour), Timezone: "Mars/Olympus"},
	} {
		_, err := s.Stats(context.Background(), uuid.NewString(), "user", filter)
		require.NotNil(t, err, name)
		require.Equal(t, 400, err.HTTPStatus, name)
	}
	// The limits themselves are allowed.
	_, err := s.Stats(context.Background(), uuid.NewString(), "user", types.StatsFilter{From: base, To: base.Add(93 * 24 * time.Hour)})
	require.Nil(t, err)
	_, err = s.Stats(context.Background(), uuid.NewString(), "user", types.StatsFilter{From: base, To: base.Add(7 * 24 * time.Hour), Granularity: types.StatsGranularityHour})
	require.Nil(t, err)
}

func TestStatsFillsEmptyBucketsAndKeepsRolledUpOnes(t *testing.T) {
	from := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	store := &statsStoreStub{points: []types.StatsPoint{
		{Bucket: from.Add(2 * time.Hour), StatsTotals: types.StatsTotals{InboundMessages: 5}},
	}}
	result, err := newStatsService(store, statsNow).Stats(context.Background(), uuid.NewString(), "user",
		types.StatsFilter{From: from, To: from.Add(4 * time.Hour), Granularity: types.StatsGranularityHour})
	require.Nil(t, err)
	require.Len(t, result.Series, 4)
	require.Equal(t, []int64{0, 0, 5, 0}, []int64{result.Series[0].InboundMessages, result.Series[1].InboundMessages, result.Series[2].InboundMessages, result.Series[3].InboundMessages})
	require.True(t, result.Series[3].Bucket.Equal(from.Add(3*time.Hour)))
}

func TestStatsDayBucketsStartAtLocalMidnight(t *testing.T) {
	// Ho Chi Minh City is UTC+7: local days start at 17:00 UTC the evening before.
	from := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC) // 10:00 local on the 8th
	to := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)  // 10:00 local on the 10th
	store := &statsStoreStub{points: []types.StatsPoint{
		{Bucket: time.Date(2026, 12, 8, 17, 0, 0, 0, time.UTC), StatsTotals: types.StatsTotals{OutboundMessages: 3}},
	}}
	result, err := newStatsService(store, statsNow).Stats(context.Background(), uuid.NewString(), "user",
		types.StatsFilter{From: from, To: to, Granularity: types.StatsGranularityDay, Timezone: "Asia/Ho_Chi_Minh"})
	require.Nil(t, err)
	require.Equal(t, "Asia/Ho_Chi_Minh", store.seriesArg.zone)
	require.Len(t, result.Series, 3, "the 8th (partial), the 9th and the 10th (partial)")
	require.True(t, result.Series[0].Bucket.Equal(time.Date(2026, 12, 7, 17, 0, 0, 0, time.UTC)))
	require.Equal(t, int64(0), result.Series[0].OutboundMessages)
	require.True(t, result.Series[1].Bucket.Equal(time.Date(2026, 12, 8, 17, 0, 0, 0, time.UTC)))
	require.Equal(t, int64(3), result.Series[1].OutboundMessages)
}

func TestStatsCarriesBotScopeAndFreshness(t *testing.T) {
	through := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	store := &statsStoreStub{scope: types.StatsScope{BotScoped: true, BotAgentID: uuid.NewString()}, through: &through}
	result, err := newStatsService(store, statsNow).Stats(context.Background(), uuid.NewString(), "user", types.StatsFilter{})
	require.Nil(t, err)
	require.True(t, result.BotScoped)
	require.True(t, result.ComputedThrough.Equal(through))
}

func TestFirstResponseAverage(t *testing.T) {
	require.Equal(t, int64(0), types.StatsTotals{}.FirstResponseAvgMs())
	require.Equal(t, int64(2500), types.StatsTotals{FirstResponseMsSum: 10000, FirstResponseCount: 4}.FirstResponseAvgMs())
}

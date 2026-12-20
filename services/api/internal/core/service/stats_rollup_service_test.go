package service

import (
	"context"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/stretchr/testify/require"
)

type rollupCall struct{ from, to, through time.Time }

type rollupStoreStub struct {
	through, earliest *time.Time
	busy              bool
	failAt            int
	calls             []rollupCall
}

func (s *rollupStoreStub) RolledThrough(context.Context) (*time.Time, *apperrors.Error) {
	return s.through, nil
}
func (s *rollupStoreStub) EarliestActivity(context.Context) (*time.Time, *apperrors.Error) {
	return s.earliest, nil
}
func (s *rollupStoreStub) Rollup(ctx context.Context, from, to, through time.Time) (bool, *apperrors.Error) {
	if s.busy {
		return false, nil
	}
	if s.failAt > 0 && len(s.calls)+1 == s.failAt {
		return false, apperrors.ErrSystemError(ctx, "boom")
	}
	s.calls = append(s.calls, rollupCall{from, to, through})
	return true, nil
}

func newRollup(store *rollupStoreStub, now time.Time) *StatsRollupService {
	s := NewStatsRollupService(store)
	s.now = func() time.Time { return now }
	return s
}

func at(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC) }

func TestRollupWithNothingYetOnlyRecordsThePosition(t *testing.T) {
	store := &rollupStoreStub{}
	hours, err := newRollup(store, at(10, 14).Add(25*time.Minute)).RunOnce(context.Background())
	require.Nil(t, err)
	require.Zero(t, hours)
	require.Equal(t, []rollupCall{{at(10, 14), at(10, 15), at(10, 14)}}, store.calls)
}

func TestRollupContinuesFromThePositionMinusTheLookback(t *testing.T) {
	position := at(10, 13)
	store := &rollupStoreStub{through: &position}
	hours, err := newRollup(store, at(10, 14).Add(25*time.Minute)).RunOnce(context.Background())
	require.Nil(t, err)
	// 72 hours behind the position through the end of the current hour: the three days, the 13:00 hour and the 14:00 hour.
	require.Equal(t, []rollupCall{{at(7, 13), at(10, 15), at(10, 14)}}, store.calls)
	require.Equal(t, 74, hours)
}

func TestRollupFirstRunWorksThroughHistoryInChunks(t *testing.T) {
	earliest := at(1, 9).Add(17 * time.Minute)
	store := &rollupStoreStub{earliest: &earliest}
	_, err := newRollup(store, at(20, 3)).RunOnce(context.Background())
	require.Nil(t, err)
	require.Equal(t, []rollupCall{
		{at(1, 9), at(8, 9), at(8, 9)},
		{at(8, 9), at(15, 9), at(15, 9)},
		{at(15, 9), at(20, 4), at(20, 3)},
	}, store.calls, "each chunk records how far it got and the last never goes past the current hour")
}

func TestRollupSkipsWhenAnotherInstanceHoldsTheLock(t *testing.T) {
	position := at(10, 13)
	store := &rollupStoreStub{through: &position, busy: true}
	hours, err := newRollup(store, at(10, 14)).RunOnce(context.Background())
	require.Nil(t, err)
	require.Zero(t, hours)
	require.Empty(t, store.calls)
}

func TestRollupStopsOnAnErrorAfterTheChunksThatSucceeded(t *testing.T) {
	earliest := at(1, 0)
	store := &rollupStoreStub{earliest: &earliest, failAt: 2}
	hours, err := newRollup(store, at(20, 3)).RunOnce(context.Background())
	require.NotNil(t, err)
	require.Equal(t, 7*24, hours)
	require.Len(t, store.calls, 1, "the position of the first chunk stands, so the next run resumes after it")
}

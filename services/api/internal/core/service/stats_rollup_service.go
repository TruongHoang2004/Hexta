package service

import (
	"context"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

const (
	// StatsLookback is how far behind its last position each rollup run recomputes. A proposal is counted in the hour it
	// was created but changes status when staff decide it, and a delivery can fail later, so recent hours stay open.
	StatsLookback = 72 * time.Hour
	// statsRollupChunk bounds one transaction, so a first run over a long history works in steps.
	statsRollupChunk = 7 * 24 * time.Hour
)

// StatsRollupService keeps the statistics rollup current. It only reads the conversation tables.
type StatsRollupService struct {
	store repository.StatsRollupStore
	now   func() time.Time
}

func NewStatsRollupService(store repository.StatsRollupStore) *StatsRollupService {
	return &StatsRollupService{store: store, now: func() time.Time { return time.Now().UTC() }}
}

// RunOnce rolls up from StatsLookback behind the last position (or from the first conversation on the first run) through
// the current hour, and reports how many hours it recomputed. Several instances may call it at once: the store lets one
// proceed and the others skip, and the run is idempotent, so a crash only costs a repeat.
func (s *StatsRollupService) RunOnce(ctx context.Context) (int, *apperrors.Error) {
	current := s.now().UTC().Truncate(time.Hour)
	end := current.Add(time.Hour)
	position, err := s.store.RolledThrough(ctx)
	if err != nil {
		return 0, err
	}
	var from time.Time
	if position != nil {
		from = position.UTC().Truncate(time.Hour).Add(-StatsLookback)
	} else {
		earliest, err := s.store.EarliestActivity(ctx)
		if err != nil {
			return 0, err
		}
		if earliest == nil {
			// Nothing to count yet; record the position so a later first conversation starts the rollup there.
			_, err := s.store.Rollup(ctx, current, end, current)
			return 0, err
		}
		from = earliest.UTC().Truncate(time.Hour)
	}
	if from.After(current) {
		from = current
	}
	hours := 0
	for from.Before(end) {
		to := from.Add(statsRollupChunk)
		if to.After(end) {
			to = end
		}
		through := to
		if through.After(current) {
			through = current
		}
		ran, err := s.store.Rollup(ctx, from, to, through)
		if err != nil {
			return hours, err
		}
		if !ran {
			return hours, nil
		}
		hours += int(to.Sub(from) / time.Hour)
		from = to
	}
	return hours, nil
}

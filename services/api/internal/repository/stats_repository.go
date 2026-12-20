package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/stats/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/statsmodel"
	"gorm.io/gorm"
)

// StatsStore reads the tenant statistics rollup. Every read filters by tenant explicitly: there is no row-level
// security, and a statistics figure must never mix tenants.
type StatsStore interface {
	ResolveScope(ctx context.Context, tenant string, filter types.StatsFilter) (types.StatsScope, *apperrors.Error)
	Totals(ctx context.Context, tenant string, scope types.StatsScope, from, to time.Time) (types.StatsTotals, *apperrors.Error)
	Series(ctx context.Context, tenant string, scope types.StatsScope, from, to time.Time, granularity, timezone string) ([]types.StatsPoint, *apperrors.Error)
	OpenConversations(ctx context.Context, tenant string, scope types.StatsScope) (int64, *apperrors.Error)
	RolledThrough(ctx context.Context) (*time.Time, *apperrors.Error)
}

// StatsRollupStore is what the stats worker needs. The rollup reads the conversation tables and writes only the stats_*
// tables, so it never crosses the messaging write boundary.
type StatsRollupStore interface {
	// RolledThrough is the hour the last run reached, nil before the first run.
	RolledThrough(ctx context.Context) (*time.Time, *apperrors.Error)
	// EarliestActivity is when the first conversation thread was created, nil for an empty database.
	EarliestActivity(ctx context.Context) (*time.Time, *apperrors.Error)
	// Rollup recomputes the whole UTC hours [from, to) for every tenant in one transaction and records through as the
	// position reached. It reports false, changing nothing, when another instance holds the rollup lock.
	Rollup(ctx context.Context, from, to, through time.Time) (bool, *apperrors.Error)
}

// StatsRepository implements both stores on the conversation database.
type StatsRepository struct{ db *gorm.DB }

func NewStatsRepository(db *gorm.DB) *StatsRepository { return &StatsRepository{db: db} }

func statsDBError(ctx context.Context) *apperrors.Error {
	// Never echo SQL or connection details into the API response.
	return apperrors.ErrSystemError(ctx, "unable to read statistics")
}

// statsRollupName is the only row of stats_rollup_state today; the column leaves room for a second rollup.
const statsRollupName = "hourly"

// statsRollupLockKey is the transaction advisory lock that keeps two workers from rolling up at once.
const statsRollupLockKey int64 = 7453201

// statsNilID stands in for a missing connection or bot in the rollup primary keys.
const statsNilID = "00000000-0000-0000-0000-000000000000"

// ResolveScope turns the connection and bot IDs of the filter into conversation-context IDs (a bot becomes its agent). An
// ID the tenant does not own resolves to nothing, so the figures are zero rather than an error that tells tenants apart.
func (r *StatsRepository) ResolveScope(ctx context.Context, tenant string, filter types.StatsFilter) (types.StatsScope, *apperrors.Error) {
	scope := types.StatsScope{}
	db := r.db.WithContext(ctx)
	if filter.ConnectionID != "" {
		var ids []string
		if err := db.Raw(`SELECT id::text FROM messaging_connections WHERE tenant_id = ? AND id = ?`, tenant, filter.ConnectionID).Scan(&ids).Error; err != nil {
			return scope, statsDBError(ctx)
		}
		if len(ids) == 0 {
			scope.NoMatch = true
		}
		scope.ConnectionIDs = ids
	}
	if filter.BotID != "" {
		var ids []string
		if err := db.Raw(`SELECT id::text FROM agents WHERE tenant_id = ? AND kind = 'bot' AND bot_id = ?`, tenant, filter.BotID).Scan(&ids).Error; err != nil {
			return scope, statsDBError(ctx)
		}
		scope.BotScoped = true
		if len(ids) == 0 {
			scope.NoMatch = true
		} else {
			scope.BotAgentID = ids[0]
		}
	}
	return scope, nil
}

// statsSelect sums every rollup column of stats_hourly.
const statsSelect = `COALESCE(sum(inbound_messages), 0) AS inbound_messages, COALESCE(sum(outbound_messages), 0) AS outbound_messages,
 COALESCE(sum(failed_messages), 0) AS failed_messages, COALESCE(sum(new_conversations), 0) AS new_conversations,
 COALESCE(sum(closed_conversations), 0) AS closed_conversations, COALESCE(sum(handoffs), 0) AS handoffs,
 COALESCE(sum(ai_sent), 0) AS ai_sent, COALESCE(sum(ai_auto_sent), 0) AS ai_auto_sent, COALESCE(sum(ai_discarded), 0) AS ai_discarded,
 COALESCE(sum(ai_errors), 0) AS ai_errors, COALESCE(sum(ai_held), 0) AS ai_held,
 COALESCE(sum(first_response_ms_sum), 0) AS first_response_ms_sum, COALESCE(sum(first_response_count), 0) AS first_response_count,
 COALESCE(sum(ai_input_tokens), 0) AS ai_input_tokens, COALESCE(sum(ai_output_tokens), 0) AS ai_output_tokens,
 COALESCE(sum(ai_cached_input_tokens), 0) AS ai_cached_input_tokens`

// hourly is stats_hourly narrowed to the tenant, the interval and the scope.
func (r *StatsRepository) hourly(ctx context.Context, tenant string, scope types.StatsScope, from, to time.Time) *gorm.DB {
	q := r.db.WithContext(ctx).Table("stats_hourly").Where("tenant_id = ? AND bucket_hour >= ? AND bucket_hour < ?", tenant, from, to)
	if scope.ConnectionIDs != nil {
		q = q.Where("connection_id IN ?", scope.ConnectionIDs)
	}
	if scope.BotScoped {
		q = q.Where("bot_agent_id = ?", scope.BotAgentID)
	}
	return q
}

// customers is stats_active_customers narrowed the same way; a bot owns no customer, so a bot scope is empty.
func (r *StatsRepository) customers(ctx context.Context, tenant string, scope types.StatsScope, from, to time.Time) *gorm.DB {
	q := r.db.WithContext(ctx).Table("stats_active_customers").Where("tenant_id = ? AND bucket_hour >= ? AND bucket_hour < ?", tenant, from, to)
	if scope.ConnectionIDs != nil {
		q = q.Where("connection_id IN ?", scope.ConnectionIDs)
	}
	return q
}

func (r *StatsRepository) Totals(ctx context.Context, tenant string, scope types.StatsScope, from, to time.Time) (types.StatsTotals, *apperrors.Error) {
	if scope.NoMatch {
		return types.StatsTotals{}, nil
	}
	var row statsmodel.TotalsRow
	if err := r.hourly(ctx, tenant, scope, from, to).Select(statsSelect).Scan(&row).Error; err != nil {
		return types.StatsTotals{}, statsDBError(ctx)
	}
	totals := persistencemap.Totals(row)
	if !scope.BotScoped {
		if err := r.customers(ctx, tenant, scope, from, to).Select("count(DISTINCT thread_id)").Scan(&totals.ActiveCustomers).Error; err != nil {
			return types.StatsTotals{}, statsDBError(ctx)
		}
	}
	return totals, nil
}

// Series groups the interval into buckets. Hour buckets are the UTC rollup hours; day buckets start at local midnight in
// timezone, which PostgreSQL resolves, so the zone database of this process is not involved.
func (r *StatsRepository) Series(ctx context.Context, tenant string, scope types.StatsScope, from, to time.Time, granularity, timezone string) ([]types.StatsPoint, *apperrors.Error) {
	if scope.NoMatch {
		return []types.StatsPoint{}, nil
	}
	bucket, args := "bucket_hour", []any{}
	if granularity == types.StatsGranularityDay {
		bucket, args = "date_trunc('day', bucket_hour, ?::text)", []any{timezone}
	}
	var rows []statsmodel.PointRow
	if err := r.hourly(ctx, tenant, scope, from, to).Select(bucket+" AS bucket, "+statsSelect, args...).Group("bucket").Order("bucket").Scan(&rows).Error; err != nil {
		return nil, statsDBError(ctx)
	}
	var customers []statsmodel.CustomerPointRow
	if !scope.BotScoped {
		if err := r.customers(ctx, tenant, scope, from, to).Select(bucket+" AS bucket, count(DISTINCT thread_id) AS customers", args...).Group("bucket").Order("bucket").Scan(&customers).Error; err != nil {
			return nil, statsDBError(ctx)
		}
	}
	return persistencemap.Points(rows, customers), nil
}

func (r *StatsRepository) OpenConversations(ctx context.Context, tenant string, scope types.StatsScope) (int64, *apperrors.Error) {
	if scope.NoMatch || scope.BotScoped {
		return 0, nil
	}
	q := r.db.WithContext(ctx).Table("messaging_conversation_views").Where("tenant_id = ? AND lifecycle = 'open'", tenant)
	if scope.ConnectionIDs != nil {
		q = q.Where("connection_id IN ?", scope.ConnectionIDs)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return 0, statsDBError(ctx)
	}
	return count, nil
}

func (r *StatsRepository) RolledThrough(ctx context.Context) (*time.Time, *apperrors.Error) {
	var rows []time.Time
	if err := r.db.WithContext(ctx).Raw(`SELECT rolled_through FROM stats_rollup_state WHERE name = ?`, statsRollupName).Scan(&rows).Error; err != nil {
		return nil, statsDBError(ctx)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	through := rows[0].UTC()
	return &through, nil
}

func (r *StatsRepository) EarliestActivity(ctx context.Context) (*time.Time, *apperrors.Error) {
	// NullTime, not *time.Time: GORM scans a time pointer as a struct and rejects the NULL of an empty table (every
	// database right after the EPIC-013 R4 reset, or a new installation).
	var earliest sql.NullTime
	if err := r.db.WithContext(ctx).Raw(`SELECT min(created_at) FROM messaging_threads`).Scan(&earliest).Error; err != nil {
		return nil, statsDBError(ctx)
	}
	if !earliest.Valid {
		return nil, nil
	}
	value := earliest.Time.UTC()
	return &value, nil
}

var errStatsRollupBusy = errors.New("another instance holds the stats rollup lock")

// Rollup deletes and rebuilds the whole hours [from, to) in one transaction, so a reader sees the old figures or the new
// ones, never a half-built hour. The statements are in stats_rollup_sql.go.
func (r *StatsRepository) Rollup(ctx context.Context, from, to, through time.Time) (bool, *apperrors.Error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked bool
		if err := tx.Raw(`SELECT pg_try_advisory_xact_lock(?)`, statsRollupLockKey).Scan(&locked).Error; err != nil {
			return err
		}
		if !locked {
			return errStatsRollupBusy
		}
		for _, statement := range statsRollupStatements {
			if err := tx.Exec(statement, sql.Named("from", from.UTC()), sql.Named("to", to.UTC())).Error; err != nil {
				return err
			}
		}
		return tx.Exec(`INSERT INTO stats_rollup_state (name, rolled_through, updated_at) VALUES (?, ?, now())
 ON CONFLICT (name) DO UPDATE SET rolled_through = GREATEST(stats_rollup_state.rolled_through, EXCLUDED.rolled_through), updated_at = now()`,
			statsRollupName, through.UTC()).Error
	})
	if errors.Is(err, errStatsRollupBusy) {
		return false, nil
	}
	if err != nil {
		return false, apperrors.ErrSystemError(ctx, "unable to roll up statistics")
	}
	return true, nil
}

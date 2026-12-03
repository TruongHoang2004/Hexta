package repository

import (
	"context"
	stderrors "errors"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	botmap "github.com/TruongHoang2004/Hexta/services/api/internal/mapper/bot/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/botmodel"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Bot runtime persistence (agent conversation migration P8c/P8d). The bot worker reads conversation state through
// the messaging store (read-only) and records its own decisions here; it never writes conversations directly: in act
// mode it acts through the bot action endpoints.

// BotRuntimeStore is the bot worker's persistence.
type BotRuntimeStore interface {
	MessagingStore
	// InsertBotDecision records a decision unless its event was already handled (false then).
	InsertBotDecision(ctx context.Context, value types.BotDecision) (bool, *apperrors.Error)
	// LockDueBotDecision locks one waiting decision that is due (nil when none), skipping rows another worker holds.
	LockDueBotDecision(ctx context.Context, now time.Time) (*types.BotDecision, *apperrors.Error)
	SaveBotDecision(ctx context.Context, value types.BotDecision) *apperrors.Error
	// WakeBotDecision makes a waiting decision of an AI run due now (P8b callback); false when there is none.
	WakeBotDecision(ctx context.Context, tenant, runID string, now time.Time) (bool, *apperrors.Error)
}

func (r *MessagingRepository) InsertBotDecision(ctx context.Context, value types.BotDecision) (bool, *apperrors.Error) {
	row := botmap.DecisionRow(value)
	result := r.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "event_id"}}, DoNothing: true}).Create(&row)
	if result.Error != nil {
		return false, salesDBError(ctx, result.Error)
	}
	return result.RowsAffected == 1, nil
}

func (r *MessagingRepository) LockDueBotDecision(ctx context.Context, now time.Time) (*types.BotDecision, *apperrors.Error) {
	var row botmodel.Decision
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
		Where("status = ? AND available_at <= ?", types.BotDecisionWaiting, now).Order("available_at").First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := botmap.Decision(row)
	return &value, nil
}

func (r *MessagingRepository) SaveBotDecision(ctx context.Context, value types.BotDecision) *apperrors.Error {
	row := botmap.DecisionRow(value)
	if err := r.db.WithContext(ctx).Model(&botmodel.Decision{}).Where("tenant_id = ? AND id = ?", value.TenantID, value.ID).
		Select("status", "route", "script_version_id", "outcome", "reason", "attempts", "available_at", "updated_at").Updates(&row).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

func (r *MessagingRepository) WakeBotDecision(ctx context.Context, tenant, runID string, now time.Time) (bool, *apperrors.Error) {
	result := r.db.WithContext(ctx).Model(&botmodel.Decision{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND available_at > ?", tenant, runID, types.BotDecisionWaiting, now).
		Updates(map[string]any{"available_at": now, "updated_at": now})
	if result.Error != nil {
		return false, salesDBError(ctx, result.Error)
	}
	return result.RowsAffected == 1, nil
}

// BotShadowRepository reads the shadow comparison for operator tooling (cmd/bot-shadow-report).
type BotShadowRepository struct{ db *gorm.DB }

func NewBotShadowRepository(db *gorm.DB) *BotShadowRepository { return &BotShadowRepository{db: db} }

// botShadowPairs classifies each shadow decision and the reply router's proposal for the same customer message:
// script:<version> when a script answered, handoff when the turn was handed to staff without a candidate, ai when the
// AI was asked (any AI outcome; shadow mode never calls the AI). Parameters: tenant, tenant ("" = every tenant), since.
const botShadowPairs = `WITH pairs AS (
	SELECT d.tenant_id, d.trigger_message_id,
		CASE WHEN d.route = 'script' THEN 'script:' || d.script_version_id WHEN d.route = 'handoff' THEN 'handoff' ELSE 'ai' END AS shadow,
		CASE WHEN p.id IS NULL THEN NULL
			WHEN p.source = 'script' AND p.ai_run_id IS NULL THEN 'script:' || p.script_version_id
			WHEN p.route = 'handoff' AND p.ai_run_id IS NULL THEN 'handoff'
			WHEN p.status = 'superseded' AND p.ai_run_id IS NULL THEN NULL
			ELSE 'ai' END AS router
	FROM bot_runtime_decisions d
	LEFT JOIN LATERAL (SELECT * FROM messaging_reply_proposals p WHERE p.tenant_id = d.tenant_id AND p.trigger_message_id = d.trigger_message_id
		AND p.requested_by IS NULL ORDER BY p.id LIMIT 1) p ON true
	WHERE d.mode = 'shadow' AND (? = '' OR d.tenant_id = ?) AND d.created_at >= ?
)`

// BotShadowReport compares shadow decisions made since `since` with the router's decisions.
func (r *BotShadowRepository) BotShadowReport(ctx context.Context, tenant string, since time.Time, sampleLimit int) (types.BotShadowReport, *apperrors.Error) {
	report := types.BotShadowReport{Tenant: tenant, ByPair: map[string]int64{}, Samples: []types.BotShadowMismatchSample{}}
	var rows []struct {
		Shadow, Router string
		Count          int64
	}
	db := r.db.WithContext(ctx)
	if err := db.Raw(botShadowPairs+` SELECT split_part(shadow, ':', 1) AS shadow, COALESCE(split_part(router, ':', 1), 'none') AS router,
		count(*) AS count FROM pairs GROUP BY 1, 2`, tenant, tenant, since).Scan(&rows).Error; err != nil {
		return report, salesDBError(ctx, err)
	}
	for _, row := range rows {
		report.ByPair[row.Shadow+"/"+row.Router] = row.Count
		report.Decisions += row.Count
	}
	var totals struct{ Compared, Matched int64 }
	if err := db.Raw(botShadowPairs+` SELECT count(*) FILTER (WHERE router IS NOT NULL) AS compared,
		count(*) FILTER (WHERE router IS NOT NULL AND shadow = router) AS matched FROM pairs`, tenant, tenant, since).Scan(&totals).Error; err != nil {
		return report, salesDBError(ctx, err)
	}
	report.Compared, report.Matched = totals.Compared, totals.Matched
	report.Mismatched = totals.Compared - totals.Matched
	if totals.Compared > 0 {
		report.MatchRate = float64(totals.Matched) / float64(totals.Compared)
	}
	if sampleLimit > 0 {
		if err := db.Raw(botShadowPairs+` SELECT tenant_id, trigger_message_id, shadow, router FROM pairs
			WHERE router IS NOT NULL AND shadow <> router ORDER BY tenant_id, trigger_message_id LIMIT ?`, tenant, tenant, since, sampleLimit).Scan(&report.Samples).Error; err != nil {
			return report, salesDBError(ctx, err)
		}
	}
	return report, nil
}

// SetBotRuntime switches one tenant between bot runtimes (P8d cutover and rollback) and returns the previous value.
// The switch applies to the next customer message: the router stops creating jobs for a v2 tenant (jobs already
// queued are still decided by it) and the bot worker starts acting.
func (r *BotShadowRepository) SetBotRuntime(ctx context.Context, tenant, runtime string) (string, *apperrors.Error) {
	if runtime != types.BotRuntimeV1 && runtime != types.BotRuntimeV2 {
		return "", apperrors.ErrBadRequest(ctx).SetDetail("runtime must be v1 or v2")
	}
	var previous []string
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Raw(`SELECT bot_runtime FROM tenants WHERE id = ? FOR UPDATE`, tenant).Scan(&previous).Error; err != nil {
			return err
		}
		if len(previous) == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.Exec(`UPDATE tenants SET bot_runtime = ? WHERE id = ?`, runtime, tenant).Error
	})
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return "", apperrors.ErrNotFound(ctx, "tenant", "not found")
	}
	if err != nil {
		return "", salesDBError(ctx, err)
	}
	return previous[0], nil
}

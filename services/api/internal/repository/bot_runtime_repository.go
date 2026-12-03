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

// Bot runtime persistence (agent conversation migration P8/P9). The bot worker reads conversation state through the
// messaging store (read-only) and records its own decisions here; it never writes conversations directly: it acts
// through the bot action endpoints. Staff ask-bot requests are recorded here by the conversation service.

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

// WaitingBotDecision returns the turn's newest waiting decision (the bot is preparing a reply), nil when none.
func (r *MessagingRepository) WaitingBotDecision(ctx context.Context, tenant, turn string) (*types.BotDecision, *apperrors.Error) {
	var row botmodel.Decision
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND turn_id = ? AND status = ?", tenant, turn, types.BotDecisionWaiting).
		Order("created_at DESC").First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := botmap.Decision(row)
	return &value, nil
}

// BotDecision reads one decision of the tenant; nil when none.
func (r *MessagingRepository) BotDecision(ctx context.Context, tenant, id string) (*types.BotDecision, *apperrors.Error) {
	var row botmodel.Decision
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id).First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := botmap.Decision(row)
	return &value, nil
}

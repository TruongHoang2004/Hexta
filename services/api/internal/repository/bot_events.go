package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/bots"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type botSnapshot struct {
	ID           string
	TenantID     string
	Name         string
	Brain        string
	TeamID       *string
	AgentID      *string
	UpdatedAt    time.Time
	AgentStatus  string
	ReviewPolicy string
}

const botSnapshotSQL = `SELECT b.id, b.tenant_id, b.name, b.brain, b.team_id, b.agent_id, b.updated_at,
	COALESCE((SELECT a.status FROM agents a WHERE a.tenant_id = b.tenant_id AND a.bot_id = b.id LIMIT 1), '') AS agent_status,
	COALESCE((SELECT a.review_policy FROM agents a WHERE a.tenant_id = b.tenant_id AND a.bot_id = b.id LIMIT 1), '') AS review_policy
	FROM bots b`

// botChangedEvent is the full current state of a bot. Version is the bot's last update in microseconds, which only
// grows per bot, so a consumer ignores replays and reordering (see bots.BotChanged).
func botChangedEvent(s botSnapshot) bots.BotChanged {
	team := ""
	if s.TeamID != nil {
		team = *s.TeamID
	}
	agent := ""
	if s.AgentID != nil {
		agent = *s.AgentID
	}
	return bots.BotChanged{TenantID: s.TenantID, BotID: s.ID, AgentID: agent, Name: s.Name, Brain: s.Brain, TeamID: team,
		Enabled: s.AgentStatus == types.AgentStatusActive, ReviewRequired: s.ReviewPolicy == types.ReviewPolicyRequired, Version: s.UpdatedAt.UnixMicro()}
}

func writeBotEvent(db *gorm.DB, s botSnapshot) error {
	payload, err := json.Marshal(botChangedEvent(s))
	if err != nil {
		return err
	}
	event := model.DomainEvent{ID: uuid.NewString(), TenantID: s.TenantID, EventType: bots.BotChangedEventType, AggregateID: s.ID,
		Payload: string(payload), State: model.DomainEventStatePending}
	return db.Table(event.OutboxTable()).Create(&event).Error
}

// emitBotChangedOn queues a bot.changed event for one AI bot (legacy script and team bots are no longer announced,
// EPIC-013 R3) through db, which is the caller's transaction (and context),
// so the registry change and its event commit together. A bot that does not exist emits nothing.
func emitBotChangedOn(db *gorm.DB, tenant, bot string) error {
	var rows []botSnapshot
	if err := db.Raw(botSnapshotSQL+` WHERE b.brain = 'ai' AND b.tenant_id = ? AND b.id = ?`, tenant, bot).Scan(&rows).Error; err != nil || len(rows) == 0 {
		return err
	}
	return writeBotEvent(db, rows[0])
}

func (r *MessagingRepository) emitBotChanged(ctx context.Context, tenant, bot string) error {
	return emitBotChangedOn(r.db.WithContext(ctx), tenant, bot)
}

// EmitAllBotEvents queues one bot.changed event per existing bot (or per bot of one tenant when tenant is set): the
// backfill that seeds the conversation context's bot agents before it relies on the feed. Snapshots keep their version,
// so running it again is harmless. It returns the number of events queued.
func (r *MessagingRepository) EmitAllBotEvents(ctx context.Context, tenant string) (int, *apperrors.Error) {
	query, args := botSnapshotSQL+` WHERE b.brain = 'ai' ORDER BY b.tenant_id, b.id`, []any{}
	if tenant != "" {
		query, args = botSnapshotSQL+` WHERE b.brain = 'ai' AND b.tenant_id = ? ORDER BY b.id`, []any{tenant}
	}
	var rows []botSnapshot
	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	for _, row := range rows {
		if err := writeBotEvent(r.db.WithContext(ctx), row); err != nil {
			return 0, salesDBError(ctx, err)
		}
	}
	return len(rows), nil
}

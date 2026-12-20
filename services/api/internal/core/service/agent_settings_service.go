package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// AgentSettingsService owns the owner's routing settings (EPIC-013, replacing inboxes and the reply-mode facade): a
// connection routes its conversations to one agent, a bot agent (an AI bot with its fallback team) or a team agent
// (one team); teams hold members; the default agent takes simulator threads and connections without their own agent.
// Every member may read them (AgentService); only the tenant owner changes them. Every change runs under the default
// agent's row lock, so routing rule changes are serialized with each other.
//
// A change never touches a conversation table and never moves an existing conversation by itself. A thread reads its
// rule through its own agent, so a change of an agent's team applies to its threads at once (D14) and a disabled bot
// agent hands its bot sessions over at their next customer message. A thread never changes agent (D11): after a
// connection's agent changes, a conversation in which a person is involved finishes on the old agent's thread (E2) and
// the customer's next conversation starts a thread with the new agent (D13).
type AgentSettingsService struct {
	store repository.AgentSettingsStore
	now   func() time.Time
}

func NewAgentSettingsService(store repository.AgentSettingsStore) *AgentSettingsService {
	return &AgentSettingsService{store: store, now: func() time.Time { return time.Now().UTC() }}
}

func validName(ctx context.Context, name string) (string, *apperrors.Error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return "", apperrors.ErrBadRequest(ctx).SetDetail("name must be 1–80 characters")
	}
	return name, nil
}

// ownerChange runs fn as the tenant owner under the default agent's row lock.
func (s *AgentSettingsService) ownerChange(ctx context.Context, tenant, actor string, fn func(repository.AgentSettingsStore) *apperrors.Error) *apperrors.Error {
	if actor == "" {
		return apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	return s.store.WithinAgentSettings(ctx, func(r repository.AgentSettingsStore) *apperrors.Error {
		scope, err := r.Scope(ctx, tenant, actor)
		if err != nil {
			return err
		}
		if !scope.Active || !scope.Member {
			return apperrors.ErrForbidden(ctx).SetDetail("active tenant membership required")
		}
		if !scope.Owner {
			return apperrors.ErrForbidden(ctx).SetDetail("only the tenant owner can change agents and teams")
		}
		if _, err := r.LockDefaultAgent(ctx, tenant); err != nil {
			return err
		}
		return fn(r)
	})
}

// validAgent normalizes an agent input inside the transaction: a name, a team of the tenant and an inactivity window
// (zero: the 24 h default).
func validAgent(ctx context.Context, r repository.AgentSettingsStore, tenant string, input *types.AgentInput) *apperrors.Error {
	name, err := validName(ctx, input.Name)
	if err != nil {
		return err
	}
	input.Name = name
	if input.InactivityMinutes == 0 {
		input.InactivityMinutes = types.InactivityDefault
	}
	if input.InactivityMinutes < types.InactivityMin || input.InactivityMinutes > types.InactivityMax {
		return apperrors.ErrBadRequest(ctx).SetDetail("session_inactivity_minutes must be between 60 and 10080")
	}
	if _, err := uuid.Parse(input.TeamID); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("team_id must be a team ID")
	}
	exists, err := r.TeamExists(ctx, tenant, input.TeamID)
	if err != nil {
		return err
	}
	if !exists {
		return apperrors.ErrBadRequest(ctx).SetDetail("team_id must be a team of this tenant")
	}
	return nil
}

// tenantAgent reads an agent of the tenant; another tenant's agent is not found.
func tenantAgent(ctx context.Context, r repository.AgentSettingsStore, tenant, id string) (*types.Agent, *apperrors.Error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("valid agent ID required")
	}
	agent, err := r.Agent(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, apperrors.ErrNotFound(ctx, "agent", "not found")
	}
	return agent, nil
}

// CreateAgent adds a bot agent (kind bot, created with its AI bot) or a team agent (kind team). It routes nothing
// until a connection names it or it becomes the default agent.
func (s *AgentSettingsService) CreateAgent(ctx context.Context, tenant, actor string, input types.AgentInput) (types.Agent, *apperrors.Error) {
	if input.Kind != types.AgentKindBot && input.Kind != types.AgentKindTeam {
		return types.Agent{}, apperrors.ErrBadRequest(ctx).SetDetail("kind must be bot or team")
	}
	var result types.Agent
	err := s.ownerChange(ctx, tenant, actor, func(r repository.AgentSettingsStore) *apperrors.Error {
		if err := validAgent(ctx, r, tenant, &input); err != nil {
			return err
		}
		count, err := r.AgentCount(ctx, tenant)
		if err != nil {
			return err
		}
		if count >= types.RoutingAgentLimit {
			return apperrors.ErrConflict(ctx, "agents", "limit reached")
		}
		var id string
		if input.Kind == types.AgentKindBot {
			id, err = r.InsertBotAgent(ctx, tenant, input, s.now())
		} else {
			id, err = r.InsertTeamAgent(ctx, tenant, input, s.now())
		}
		if err != nil {
			return err
		}
		if input.Default {
			if err := r.SetDefaultAgent(ctx, tenant, id, s.now()); err != nil {
				return err
			}
		}
		agent, err := r.Agent(ctx, tenant, id)
		if err != nil {
			return err
		}
		result = *agent
		return r.Audit(ctx, tenant, actor, "messaging.agent_created", "agent", id, map[string]any{
			"kind": agent.Kind, "name": agent.Name, "team_id": agent.TeamID, "status": agent.Status, "review_policy": agent.ReviewPolicy,
			"session_inactivity_minutes": agent.InactivityMinutes, "default": agent.Default,
		})
	})
	return result, err
}

// UpdateAgent replaces an agent's name, team and inactivity window; a bot agent also takes enabled and review (its bot
// follows the name). Default true makes it the default agent; the default flag cannot be cleared directly. A disabled
// bot agent takes no new conversations (they wait for its team) and a conversation its bot handles is handed to the
// team (reason bot_off) by its next customer message. A new team applies to the agent's threads at once (D14): its
// waiting conversations are then for the new team's members.
func (s *AgentSettingsService) UpdateAgent(ctx context.Context, tenant, actor, id string, input types.AgentInput) (types.Agent, *apperrors.Error) {
	var result types.Agent
	err := s.ownerChange(ctx, tenant, actor, func(r repository.AgentSettingsStore) *apperrors.Error {
		before, err := tenantAgent(ctx, r, tenant, id)
		if err != nil {
			return err
		}
		if input.Kind != "" && input.Kind != before.Kind {
			return apperrors.ErrBadRequest(ctx).SetDetail("an agent's kind cannot change")
		}
		if before.Default && !input.Default {
			return apperrors.ErrBadRequest(ctx).SetDetail("make another agent the default instead")
		}
		if err := validAgent(ctx, r, tenant, &input); err != nil {
			return err
		}
		if err := r.SaveAgent(ctx, tenant, id, input, s.now()); err != nil {
			return err
		}
		if input.Default && !before.Default {
			if err := r.SetDefaultAgent(ctx, tenant, id, s.now()); err != nil {
				return err
			}
		}
		after, err := r.Agent(ctx, tenant, id)
		if err != nil {
			return err
		}
		result = *after
		return r.Audit(ctx, tenant, actor, "messaging.agent_updated", "agent", id, map[string]any{
			"before_name": before.Name, "after_name": after.Name, "before_team_id": before.TeamID, "after_team_id": after.TeamID,
			"before_status": before.Status, "after_status": after.Status, "before_review_policy": before.ReviewPolicy, "after_review_policy": after.ReviewPolicy,
			"before_session_inactivity_minutes": before.InactivityMinutes, "after_session_inactivity_minutes": after.InactivityMinutes,
			"before_default": before.Default, "after_default": after.Default,
		})
	})
	return result, err
}

// SetConnectionAgent points a channel connection of the tenant at an agent. The connection row is locked, so the
// change waits for customer messages being stored on it, and only connection_agents changes: no thread, session or
// message is touched. Existing threads keep their agent (D11). A customer whose conversation a person is involved in
// (waiting for the team, or handled by a member) finishes it on the old agent's thread (E2); a bot session of the old
// agent is closed by the customer's next message; and from then on the customer's messages go to a new thread with
// the new agent, while the old thread keeps its history (D13).
func (s *AgentSettingsService) SetConnectionAgent(ctx context.Context, tenant, actor, connection string, input types.ConnectionAgentInput) (types.Agent, *apperrors.Error) {
	if _, err := uuid.Parse(connection); err != nil {
		return types.Agent{}, apperrors.ErrBadRequest(ctx).SetDetail("valid connection ID required")
	}
	var result types.Agent
	err := s.ownerChange(ctx, tenant, actor, func(r repository.AgentSettingsStore) *apperrors.Error {
		agent, err := tenantAgent(ctx, r, tenant, input.AgentID)
		if err != nil {
			if err.GetHttpStatus() == 404 {
				return apperrors.ErrBadRequest(ctx).SetDetail("agent_id must be an agent of this tenant")
			}
			return err
		}
		from, ok, err := r.LockConnection(ctx, tenant, connection)
		if err != nil {
			return err
		}
		if !ok {
			return apperrors.ErrNotFound(ctx, "connection", "not found")
		}
		if from != agent.ID {
			if err := r.SetConnectionAgent(ctx, tenant, connection, agent.ID, s.now()); err != nil {
				return err
			}
			if err := r.Audit(ctx, tenant, actor, "messaging.connection_agent_changed", "connection", connection, map[string]any{
				"from_agent_id": from, "to_agent_id": agent.ID,
			}); err != nil {
				return err
			}
		}
		result = *agent
		return nil
	})
	return result, err
}

// UpdateBot replaces an AI bot's name, whether its agent is enabled, whether its replies wait for staff review and its
// AI answer opt-ins (PUT /bots/:id; the agent settings change the same fields on the bot agent).
func (s *AgentSettingsService) UpdateBot(ctx context.Context, tenant, actor, id string, input types.BotInput) (types.Bot, *apperrors.Error) {
	if _, err := uuid.Parse(id); err != nil {
		return types.Bot{}, apperrors.ErrBadRequest(ctx).SetDetail("valid bot ID required")
	}
	name, err := validName(ctx, input.Name)
	if err != nil {
		return types.Bot{}, err
	}
	input.Name = name
	var result types.Bot
	err = s.ownerChange(ctx, tenant, actor, func(r repository.AgentSettingsStore) *apperrors.Error {
		before, err := r.Bot(ctx, tenant, id)
		if err != nil {
			return err
		}
		if err := botAutoAnswers(ctx, &input, *before); err != nil {
			return err
		}
		if err := r.SaveBot(ctx, tenant, id, input, s.now()); err != nil {
			return err
		}
		after, err := r.Bot(ctx, tenant, id)
		if err != nil {
			return err
		}
		result = *after
		return r.Audit(ctx, tenant, actor, "messaging.bot_updated", "bot", id, map[string]any{
			"before_name": before.Name, "after_name": after.Name, "before_enabled": before.Enabled, "after_enabled": after.Enabled,
			"before_review_required": before.ReviewRequired, "after_review_required": after.ReviewRequired,
			"before_auto_send_answers": before.AutoSendAnswers, "after_auto_send_answers": after.AutoSendAnswers,
			"before_auto_send_written_answers": before.AutoSendWrittenAnswers, "after_auto_send_written_answers": after.AutoSendWrittenAnswers,
			"reviewed": after.Stats.Reviewed, "accepted": after.Stats.Accepted,
		})
	})
	return result, err
}

// botAutoAnswers resolves a bot update's AI answer opt-ins (channel routing plan B1): nil keeps the current value; they
// apply only while the bot is enabled without review (a bot that is disabled or reviews every reply loses both).
func botAutoAnswers(ctx context.Context, input *types.BotInput, before types.Bot) *apperrors.Error {
	answers, written := before.AutoSendAnswers, before.AutoSendWrittenAnswers
	requested := false
	if input.AutoSendAnswers != nil {
		answers, requested = *input.AutoSendAnswers, requested || *input.AutoSendAnswers
	}
	if input.AutoSendWrittenAnswers != nil {
		written, requested = *input.AutoSendWrittenAnswers, requested || *input.AutoSendWrittenAnswers
	}
	if requested && (!input.Enabled || input.ReviewRequired) {
		return apperrors.ErrBadRequest(ctx).SetDetail("automatic AI answers need the bot enabled without review")
	}
	if !input.Enabled || input.ReviewRequired {
		answers, written = false, false
	}
	input.AutoSendAnswers, input.AutoSendWrittenAnswers = &answers, &written
	return nil
}

// CreateTeam adds a team with its members (a team agent's team, or a bot agent's fallback team).
func (s *AgentSettingsService) CreateTeam(ctx context.Context, tenant, actor string, input types.TeamInput) (types.Team, *apperrors.Error) {
	var result types.Team
	err := s.ownerChange(ctx, tenant, actor, func(r repository.AgentSettingsStore) *apperrors.Error {
		if err := validTeam(ctx, r, tenant, &input); err != nil {
			return err
		}
		count, err := r.TeamCount(ctx, tenant)
		if err != nil {
			return err
		}
		if count >= types.TeamListLimit {
			return apperrors.ErrConflict(ctx, "teams", "limit reached")
		}
		id, err := r.InsertTeam(ctx, tenant, input, s.now())
		if err != nil {
			return err
		}
		team, err := r.Team(ctx, tenant, id)
		if err != nil {
			return err
		}
		result = *team
		return r.Audit(ctx, tenant, actor, "messaging.team_created", "team", id, map[string]any{"name": team.Name, "member_ids": team.MemberIDs})
	})
	return result, err
}

// UpdateTeam replaces a team's name and members. The default team follows the tenant's members and cannot be edited.
func (s *AgentSettingsService) UpdateTeam(ctx context.Context, tenant, actor, id string, input types.TeamInput) (types.Team, *apperrors.Error) {
	if _, err := uuid.Parse(id); err != nil {
		return types.Team{}, apperrors.ErrBadRequest(ctx).SetDetail("valid team ID required")
	}
	var result types.Team
	err := s.ownerChange(ctx, tenant, actor, func(r repository.AgentSettingsStore) *apperrors.Error {
		before, err := r.Team(ctx, tenant, id)
		if err != nil {
			return err
		}
		if before.Default {
			return apperrors.ErrBadRequest(ctx).SetDetail("the default team follows the members and cannot be edited")
		}
		if err := validTeam(ctx, r, tenant, &input); err != nil {
			return err
		}
		if err := r.SaveTeam(ctx, tenant, id, input, s.now()); err != nil {
			return err
		}
		after, err := r.Team(ctx, tenant, id)
		if err != nil {
			return err
		}
		result = *after
		return r.Audit(ctx, tenant, actor, "messaging.team_updated", "team", id, map[string]any{
			"before_name": before.Name, "after_name": after.Name,
			"before_member_ids": before.MemberIDs, "after_member_ids": after.MemberIDs,
		})
	})
	return result, err
}

// validTeam normalizes a team input: a name and 1–TeamMemberLimit distinct current members of the tenant, by user ID.
// A team needs at least one member: with none, only the owner could take its agent's waiting conversations (E8).
func validTeam(ctx context.Context, r repository.AgentSettingsStore, tenant string, input *types.TeamInput) *apperrors.Error {
	name, err := validName(ctx, input.Name)
	if err != nil {
		return err
	}
	input.Name = name
	members := []string{}
	seen := map[string]bool{}
	for _, id := range input.MemberIDs {
		if id == "" || len(id) > 255 {
			return apperrors.ErrBadRequest(ctx).SetDetail("member_ids must be member IDs")
		}
		if !seen[id] {
			seen[id] = true
			members = append(members, id)
		}
	}
	if len(members) == 0 || len(members) > types.TeamMemberLimit {
		return apperrors.ErrBadRequest(ctx).SetDetail("a team needs 1–500 members")
	}
	current, err := r.CurrentMembers(ctx, tenant, members)
	if err != nil {
		return err
	}
	if len(current) != len(members) {
		return apperrors.ErrBadRequest(ctx).SetDetail("member_ids must be current members of this tenant")
	}
	input.MemberIDs = current
	return nil
}

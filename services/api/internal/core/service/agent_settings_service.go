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

// AgentSettingsService owns the owner's routing settings (EPIC-013 R3, replacing inboxes and the reply-mode facade): a
// connection routes new threads to one agent, a bot agent (an AI bot with its fallback team) or a team agent (one
// team); teams hold members; the default agent takes simulator threads and connections without their own agent.
// Every member may read them (AgentService); only the tenant owner changes them. Every change runs under the default
// agent's row lock, so routing rule changes are serialized with each other. A change never moves control of an
// existing conversation: ingress, the router and the bot worker read the rule when they act, and after a connection's
// agent changes its bot-handled open turns only get their dual-written bot and team realigned (RealignTurns).
type AgentSettingsService struct {
	store repository.AgentSettingsStore
	now   func() time.Time
	// maintenance, when set, runs the turn realignment of a connection's agent change after the settings transaction
	// commits (the public API never writes turns). Unset, the realignment runs inside the transaction.
	maintenance TurnMaintenance
}

func NewAgentSettingsService(store repository.AgentSettingsStore) *AgentSettingsService {
	return &AgentSettingsService{store: store, now: func() time.Time { return time.Now().UTC() }}
}

// WithMaintenance defers turn realignment to the messaging command process, after the settings commit.
func (s *AgentSettingsService) WithMaintenance(m TurnMaintenance) *AgentSettingsService {
	s.maintenance = m
	return s
}

func validName(ctx context.Context, name string) (string, *apperrors.Error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return "", apperrors.ErrBadRequest(ctx).SetDetail("name must be 1–80 characters")
	}
	return name, nil
}

// ownerChange runs fn as the tenant owner under the default agent's row lock. Realignments requested inside run
// after the transaction commits when a maintenance client is set.
func (s *AgentSettingsService) ownerChange(ctx context.Context, tenant, actor string, fn func(repository.AgentSettingsStore) *apperrors.Error) *apperrors.Error {
	if actor == "" {
		return apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	var deferred []realignRequest
	err := s.store.WithinAgentSettings(ctx, func(r repository.AgentSettingsStore) *apperrors.Error {
		// A retried transaction starts over, so its recorded requests do too.
		deferred = nil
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
		if s.maintenance != nil {
			r = &deferredRealign{AgentSettingsStore: r, out: &deferred}
		}
		return fn(r)
	})
	if err != nil {
		return err
	}
	// The settings are committed; the cascade recomputes from them. If it fails the caller sees the error and the
	// turns keep their previous derived bot and team until the next realignment (see cmd/turn-assignment-check).
	for _, request := range deferred {
		if _, err := s.maintenance.RealignTurns(ctx, tenant, request.connection); err != nil {
			return err
		}
	}
	return nil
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

// routingAgent reads a bot or team agent of the tenant; any other ID (a human agent row, a legacy script bot agent,
// another tenant's agent) is not found.
func routingAgent(ctx context.Context, r repository.AgentSettingsStore, tenant, id string) (*types.Agent, *apperrors.Error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("valid agent ID required")
	}
	agent, err := r.Agent(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	if agent == nil || !agent.RoutingAgent() {
		return nil, apperrors.ErrNotFound(ctx, "agent", "not found")
	}
	return agent, nil
}

// CreateAgent adds a bot agent (kind ai, created with its AI bot) or a team agent (kind team). It routes nothing until
// a connection names it or it becomes the default agent.
func (s *AgentSettingsService) CreateAgent(ctx context.Context, tenant, actor string, input types.AgentInput) (types.Agent, *apperrors.Error) {
	if input.Kind != types.BotKindAI && input.Kind != types.AgentKindTeam {
		return types.Agent{}, apperrors.ErrBadRequest(ctx).SetDetail("kind must be ai or team")
	}
	var result types.Agent
	err := s.ownerChange(ctx, tenant, actor, func(r repository.AgentSettingsStore) *apperrors.Error {
		if err := validAgent(ctx, r, tenant, &input); err != nil {
			return err
		}
		count, err := r.RoutingAgentCount(ctx, tenant)
		if err != nil {
			return err
		}
		if count >= types.RoutingAgentLimit {
			return apperrors.ErrConflict(ctx, "agents", "limit reached")
		}
		var id string
		if input.Kind == types.BotKindAI {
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

// UpdateAgent replaces a routing agent's name, team and inactivity window; a bot agent also takes enabled and review
// (its bot follows the name). Default true makes it the default agent; the default flag cannot be cleared directly.
// A disabled bot agent takes no new conversations (they wait for its team) and a bot-handled conversation is handed
// to staff (reason bot_off) by its next customer message.
func (s *AgentSettingsService) UpdateAgent(ctx context.Context, tenant, actor, id string, input types.AgentInput) (types.Agent, *apperrors.Error) {
	var result types.Agent
	err := s.ownerChange(ctx, tenant, actor, func(r repository.AgentSettingsStore) *apperrors.Error {
		before, err := routingAgent(ctx, r, tenant, id)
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

// SetConnectionAgent points a channel connection of the tenant at a routing agent. The connection row is locked, so
// the change waits for customer messages being stored on it. Until R4 the connection's existing threads follow the
// new agent from their next customer message, and their open turns' dual-written bot and team are realigned.
func (s *AgentSettingsService) SetConnectionAgent(ctx context.Context, tenant, actor, connection string, input types.ConnectionAgentInput) (types.Agent, *apperrors.Error) {
	if _, err := uuid.Parse(connection); err != nil {
		return types.Agent{}, apperrors.ErrBadRequest(ctx).SetDetail("valid connection ID required")
	}
	var result types.Agent
	err := s.ownerChange(ctx, tenant, actor, func(r repository.AgentSettingsStore) *apperrors.Error {
		agent, err := routingAgent(ctx, r, tenant, input.AgentID)
		if err != nil {
			if err.GetHttpStatus() == 404 {
				return apperrors.ErrBadRequest(ctx).SetDetail("agent_id must be a bot or team agent of this tenant")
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
			if _, err := r.RealignTurns(ctx, tenant, connection); err != nil {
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
		return r.Audit(ctx, tenant, actor, "messaging.team_created", "team", id, map[string]any{"name": team.Name, "agent_ids": team.AgentIDs, "member_ids": team.MemberIDs})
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
			"before_name": before.Name, "after_name": after.Name, "before_agent_ids": before.AgentIDs, "after_agent_ids": after.AgentIDs,
			"before_member_ids": before.MemberIDs, "after_member_ids": after.MemberIDs,
		})
	})
	return result, err
}

// validTeam normalizes a team input: a name and 1–TeamMemberLimit distinct current members of the tenant with an
// active human agent, named by user ID (member_ids, EPIC-013 R2) or by the older agent ID (agent_ids); when both are
// given they must name the same people. It fills both lists, ordered by user ID, so the team is written to
// team_members and team_agents alike.
func validTeam(ctx context.Context, r repository.AgentSettingsStore, tenant string, input *types.TeamInput) *apperrors.Error {
	name, err := validName(ctx, input.Name)
	if err != nil {
		return err
	}
	input.Name = name
	members, agents := []string{}, []string{}
	seen := map[string]bool{}
	for _, id := range input.MemberIDs {
		if id == "" || len(id) > 255 {
			return apperrors.ErrBadRequest(ctx).SetDetail("member_ids must be member IDs")
		}
		if !seen["m:"+id] {
			seen["m:"+id] = true
			members = append(members, id)
		}
	}
	for _, id := range input.AgentIDs {
		if _, err := uuid.Parse(id); err != nil {
			return apperrors.ErrBadRequest(ctx).SetDetail("agent_ids must be agent IDs")
		}
		if !seen["a:"+id] {
			seen["a:"+id] = true
			agents = append(agents, id)
		}
	}
	size := max(len(members), len(agents))
	if size == 0 || size > types.TeamMemberLimit {
		return apperrors.ErrBadRequest(ctx).SetDetail("a team needs 1–500 members")
	}
	refs, err := r.ActiveTeamMembers(ctx, tenant, members, agents)
	if err != nil {
		return err
	}
	byMember, byAgent := map[string]string{}, map[string]string{}
	for _, ref := range refs {
		byMember[ref.MemberID], byAgent[ref.AgentID] = ref.AgentID, ref.MemberID
	}
	for _, id := range members {
		if byMember[id] == "" {
			return apperrors.ErrBadRequest(ctx).SetDetail("member_ids must be active members of this tenant")
		}
	}
	for _, id := range agents {
		if byAgent[id] == "" {
			return apperrors.ErrBadRequest(ctx).SetDetail("agent_ids must be active members of this tenant")
		}
	}
	if len(members) > 0 && len(agents) > 0 {
		same := len(members) == len(agents)
		for _, id := range agents {
			same = same && seen["m:"+byAgent[id]]
		}
		if !same {
			return apperrors.ErrBadRequest(ctx).SetDetail("member_ids and agent_ids must name the same members")
		}
	}
	input.MemberIDs, input.AgentIDs = []string{}, []string{}
	for _, ref := range refs {
		// refs may hold a person named by one list only when the other list was empty.
		if (len(members) == 0 || seen["m:"+ref.MemberID]) && (len(agents) == 0 || seen["a:"+ref.AgentID]) {
			input.MemberIDs = append(input.MemberIDs, ref.MemberID)
			input.AgentIDs = append(input.AgentIDs, ref.AgentID)
		}
	}
	return nil
}

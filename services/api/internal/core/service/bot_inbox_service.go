package service

import (
	"context"
	"strings"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Bots and inbox settings (agent conversation migration P7b, owner decisions Q4, Q5 and Q7). The tenant owner creates
// bots and decides, per inbox, which bot replies on its channels (none: conversations go straight to the fallback
// team), the fallback team and the turn inactivity window; channel connections move between inboxes. Every change
// runs under the reply settings row lock, like the reply mode, so routing rule changes stay serialized with each
// other and with automatic AI answers. A change never moves control of an existing conversation: bot-handled open
// turns only get their dual-written bot and inbox realigned (repository RealignTurns), and the next customer message
// is routed by the new rule. The reply mode stays a facade over the default inbox: when a change alters what the
// default inbox does, the settings version and mode mirror follow (syncReplyMirror).

func validName(ctx context.Context, name string) (string, *apperrors.Error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return "", apperrors.ErrBadRequest(ctx).SetDetail("name must be 1–80 characters")
	}
	return name, nil
}

// ownerChange runs fn as the tenant owner under the settings row lock and then keeps the reply-mode mirror in step
// with the default inbox.
func (s *ReplySettingsService) ownerChange(ctx context.Context, tenant, actor, source string, fn func(repository.ReplySettingsStore) *apperrors.Error) *apperrors.Error {
	return s.within(ctx, tenant, actor, func(r repository.ReplySettingsStore, scope types.MessagingScope) *apperrors.Error {
		if !scope.Owner {
			return apperrors.ErrForbidden(ctx).SetDetail("only the tenant owner can change bots and inboxes")
		}
		before, err := currentSettings(ctx, r, tenant, true)
		if err != nil {
			return err
		}
		if err := fn(r); err != nil {
			return err
		}
		return s.syncReplyMirror(ctx, r, tenant, actor, before, source)
	})
}

// syncReplyMirror saves the settings row when a bot or inbox change altered the mode derived from the default inbox:
// the version moves on, the mirror follows and the auto_send_answers opt-in is cleared outside auto_send, as a reply
// mode change through applyMode would do.
func (s *ReplySettingsService) syncReplyMirror(ctx context.Context, r repository.ReplySettingsStore, tenant, actor string, before types.ReplySettings, source string) *apperrors.Error {
	routing, err := r.DefaultInboxRouting(ctx, tenant)
	if err != nil {
		return err
	}
	mode := routing.ReplyMode()
	if mode == before.Mode {
		return nil
	}
	answers := before.AutoSendAnswers && mode == types.ReplyModeAutoSend
	written := before.AutoSendWrittenAnswers && mode == types.ReplyModeAutoSend
	next := types.ReplySettings{TenantID: tenant, Mode: mode, AutoSendAnswers: answers, AutoSendWrittenAnswers: written, Configured: true, Version: before.Version + 1, UpdatedBy: actor, UpdatedAt: s.now()}
	if err := r.SaveReplySettings(ctx, next, !before.Configured); err != nil {
		return err
	}
	if err := r.Audit(ctx, tenant, actor, "messaging.reply_mode_changed", "tenant_reply_settings", tenant, map[string]any{
		"before": before.Mode, "before_configured": before.Configured, "after": mode, "version": next.Version, "source": source,
	}); err != nil {
		return err
	}
	if before.AutoSendAnswers != answers {
		if err := r.Audit(ctx, tenant, actor, "messaging.auto_send_answers_changed", "tenant_reply_settings", tenant, map[string]any{
			"before": before.AutoSendAnswers, "after": answers, "version": next.Version,
		}); err != nil {
			return err
		}
	}
	if before.AutoSendWrittenAnswers != written {
		return r.Audit(ctx, tenant, actor, "messaging.auto_send_written_answers_changed", "tenant_reply_settings", tenant, map[string]any{
			"before": before.AutoSendWrittenAnswers, "after": written, "version": next.Version,
		})
	}
	return nil
}

// CreateBot adds a bot (brain ai or script) with its bot agent. It replies nowhere until an inbox names it.
func (s *ReplySettingsService) CreateBot(ctx context.Context, tenant, actor string, input types.BotInput) (types.Bot, *apperrors.Error) {
	name, err := validName(ctx, input.Name)
	if err != nil {
		return types.Bot{}, err
	}
	input.Name = name
	if input.Brain != types.BotBrainAI && input.Brain != types.BotBrainScript && input.Brain != types.BotBrainTeam {
		return types.Bot{}, apperrors.ErrBadRequest(ctx).SetDetail("brain must be ai, script or team")
	}
	input.AutoSendAnswers, input.AutoSendWrittenAnswers = nil, nil
	var result types.Bot
	err = s.ownerChange(ctx, tenant, actor, "bot", func(r repository.ReplySettingsStore) *apperrors.Error {
		if err := botTeam(ctx, r, tenant, input.Brain, input.TeamID); err != nil {
			return err
		}
		count, err := r.BotCount(ctx, tenant)
		if err != nil {
			return err
		}
		if count >= types.BotListLimit {
			return apperrors.ErrConflict(ctx, "bots", "limit reached")
		}
		id, err := r.InsertBot(ctx, tenant, input, s.now())
		if err != nil {
			return err
		}
		bot, err := r.Bot(ctx, tenant, id)
		if err != nil {
			return err
		}
		result = *bot
		return r.Audit(ctx, tenant, actor, "messaging.bot_created", "bot", id, map[string]any{
			"name": bot.Name, "brain": bot.Brain, "team_id": bot.TeamID, "enabled": bot.Enabled, "review_required": bot.ReviewRequired,
		})
	})
	return result, err
}

// UpdateBot replaces a bot's name, whether it is enabled and whether its replies wait for staff review; the change
// applies to every inbox the bot serves. A disabled bot takes no new conversations (they go to the fallback team) and
// a bot-handled conversation is handed to staff (reason bot_off) by its next customer message.
func (s *ReplySettingsService) UpdateBot(ctx context.Context, tenant, actor, id string, input types.BotInput) (types.Bot, *apperrors.Error) {
	if _, err := uuid.Parse(id); err != nil {
		return types.Bot{}, apperrors.ErrBadRequest(ctx).SetDetail("valid bot ID required")
	}
	name, err := validName(ctx, input.Name)
	if err != nil {
		return types.Bot{}, err
	}
	input.Name = name
	var result types.Bot
	err = s.ownerChange(ctx, tenant, actor, "bot", func(r repository.ReplySettingsStore) *apperrors.Error {
		before, err := r.Bot(ctx, tenant, id)
		if err != nil {
			return err
		}
		// A team bot keeps a team (the request may name another one); any other bot has none.
		if before.Brain == types.BotBrainTeam && input.TeamID == "" {
			input.TeamID = before.TeamID
		}
		if err := botTeam(ctx, r, tenant, before.Brain, input.TeamID); err != nil {
			return err
		}
		if err := s.botAutoAnswers(ctx, r, tenant, *before, &input); err != nil {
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
			"before_team_id": before.TeamID, "after_team_id": after.TeamID,
			"before_auto_send_answers": before.AutoSendAnswers, "after_auto_send_answers": after.AutoSendAnswers,
			"before_auto_send_written_answers": before.AutoSendWrittenAnswers, "after_auto_send_written_answers": after.AutoSendWrittenAnswers,
			"reviewed": after.Stats.Reviewed, "accepted": after.Stats.Accepted,
		})
	})
	return result, err
}

// botAutoAnswers resolves a bot update's AI answer opt-ins (channel routing plan B1; owner decisions 2026-11-30 and
// 2026-12-04 per bot): nil keeps the current value; only an AI bot can opt in, and only while it is enabled without
// review (a bot that is disabled or reviews every reply loses both, so turning review off again needs a fresh
// opt-in); turning one on needs this bot's own staff-reviewed answers to meet the readiness bar. It leaves both set.
func (s *ReplySettingsService) botAutoAnswers(ctx context.Context, r repository.ReplySettingsStore, tenant string, before types.Bot, input *types.BotInput) *apperrors.Error {
	answers, written := before.AutoSendAnswers, before.AutoSendWrittenAnswers
	requested := false
	if input.AutoSendAnswers != nil {
		answers, requested = *input.AutoSendAnswers, requested || *input.AutoSendAnswers
	}
	if input.AutoSendWrittenAnswers != nil {
		written, requested = *input.AutoSendWrittenAnswers, requested || *input.AutoSendWrittenAnswers
	}
	if requested && before.Brain != types.BotBrainAI {
		return apperrors.ErrBadRequest(ctx).SetDetail("only an AI bot can send AI answers automatically")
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

// botTeam checks the team of a bot: a team bot names a team of the tenant, any other bot names none.
func botTeam(ctx context.Context, r repository.ReplySettingsStore, tenant, brain, team string) *apperrors.Error {
	if brain != types.BotBrainTeam {
		if team != "" {
			return apperrors.ErrBadRequest(ctx).SetDetail("team_id is only accepted for a team bot")
		}
		return nil
	}
	if _, err := uuid.Parse(team); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("a team bot needs team_id")
	}
	exists, err := r.TeamExists(ctx, tenant, team)
	if err != nil {
		return err
	}
	if !exists {
		return apperrors.ErrBadRequest(ctx).SetDetail("team_id must be a team of this tenant")
	}
	return nil
}

// CreateTeam adds a team with its members (owner decision 2026-12-06: a team bot gives conversations to a team of one
// or more members).
func (s *ReplySettingsService) CreateTeam(ctx context.Context, tenant, actor string, input types.TeamInput) (types.Team, *apperrors.Error) {
	var result types.Team
	err := s.ownerChange(ctx, tenant, actor, "team", func(r repository.ReplySettingsStore) *apperrors.Error {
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
func (s *ReplySettingsService) UpdateTeam(ctx context.Context, tenant, actor, id string, input types.TeamInput) (types.Team, *apperrors.Error) {
	if _, err := uuid.Parse(id); err != nil {
		return types.Team{}, apperrors.ErrBadRequest(ctx).SetDetail("valid team ID required")
	}
	var result types.Team
	err := s.ownerChange(ctx, tenant, actor, "team", func(r repository.ReplySettingsStore) *apperrors.Error {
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
func validTeam(ctx context.Context, r repository.ReplySettingsStore, tenant string, input *types.TeamInput) *apperrors.Error {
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

// inboxTarget validates an inbox input inside the transaction and returns the first agent it names (nil: no bot).
func inboxTarget(ctx context.Context, r repository.ReplySettingsStore, tenant string, input *types.InboxInput) (*string, *apperrors.Error) {
	name, err := validName(ctx, input.Name)
	if err != nil {
		return nil, err
	}
	input.Name = name
	if input.InactivityMinutes == 0 {
		input.InactivityMinutes = types.InboxInactivityDefault
	}
	if input.InactivityMinutes < types.InboxInactivityMin || input.InactivityMinutes > types.InboxInactivityMax {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("turn_inactivity_minutes must be between 60 and 10080")
	}
	if _, err := uuid.Parse(input.FallbackTeamID); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("fallback_team_id must be a team ID")
	}
	exists, err := r.TeamExists(ctx, tenant, input.FallbackTeamID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("fallback_team_id must be a team of this tenant")
	}
	if input.FirstAgentID != "" {
		if input.BotID != "" {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("name the bot with first_agent_id or bot_id, not both")
		}
		if _, err := uuid.Parse(input.FirstAgentID); err != nil {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("first_agent_id must be an agent ID")
		}
		agent, err := r.Agent(ctx, tenant, input.FirstAgentID)
		if err != nil {
			return nil, err
		}
		// Any kind may take an inbox's conversations; a known kind is required, and a person must be an active member.
		if agent == nil {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("first_agent_id must be a bot of this tenant")
		}
		if _, known := types.BotKinds[agent.Kind]; !known {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("first_agent_id must be a bot of this tenant")
		}
		if agent.Kind == types.BotKindPerson && agent.Status != types.AgentStatusActive {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("first_agent_id must be an active member")
		}
		return &agent.ID, nil
	}
	if input.BotID == "" {
		return nil, nil
	}
	if _, err := uuid.Parse(input.BotID); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("bot_id must be a bot ID")
	}
	bot, err := r.Bot(ctx, tenant, input.BotID)
	if err != nil {
		if err.GetHttpStatus() == 404 {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("bot_id must be a bot of this tenant")
		}
		return nil, err
	}
	return &bot.AgentID, nil
}

func inboxSettings(ctx context.Context, r repository.ReplySettingsStore, tenant, id string) (types.InboxSettings, *apperrors.Error) {
	inbox, err := r.Inbox(ctx, tenant, id)
	if err != nil {
		return types.InboxSettings{}, err
	}
	routing, err := r.DefaultInboxRouting(ctx, tenant)
	if !inbox.Default {
		routing = types.InboxRouting{}
	}
	return types.InboxSettings{Inbox: *inbox, Routing: routing}, err
}

// CreateInbox adds an inbox without connections; move channel connections into it with MoveConnection.
func (s *ReplySettingsService) CreateInbox(ctx context.Context, tenant, actor string, input types.InboxInput) (types.InboxSettings, *apperrors.Error) {
	var result types.InboxSettings
	err := s.ownerChange(ctx, tenant, actor, "inbox", func(r repository.ReplySettingsStore) *apperrors.Error {
		first, err := inboxTarget(ctx, r, tenant, &input)
		if err != nil {
			return err
		}
		id, err := r.InsertInbox(ctx, tenant, input, first, s.now())
		if err != nil {
			return err
		}
		if result, err = inboxSettings(ctx, r, tenant, id); err != nil {
			return err
		}
		return r.Audit(ctx, tenant, actor, "messaging.inbox_created", "inbox", id, map[string]any{
			"name": input.Name, "bot_id": input.BotID, "first_agent_id": agentRef(first), "fallback_team_id": input.FallbackTeamID, "turn_inactivity_minutes": input.InactivityMinutes,
		})
	})
	return result, err
}

// UpdateInbox replaces an inbox's name, bot (empty: none), fallback team and inactivity window. Bot-handled open turns
// of the inbox are realigned to the new bot; nothing is sent and control does not change.
func (s *ReplySettingsService) UpdateInbox(ctx context.Context, tenant, actor, id string, input types.InboxInput) (types.InboxSettings, *apperrors.Error) {
	if _, err := uuid.Parse(id); err != nil {
		return types.InboxSettings{}, apperrors.ErrBadRequest(ctx).SetDetail("valid inbox ID required")
	}
	var result types.InboxSettings
	err := s.ownerChange(ctx, tenant, actor, "inbox", func(r repository.ReplySettingsStore) *apperrors.Error {
		before, err := r.Inbox(ctx, tenant, id)
		if err != nil {
			return err
		}
		first, err := inboxTarget(ctx, r, tenant, &input)
		if err != nil {
			return err
		}
		if err := r.SaveInbox(ctx, tenant, id, input, first, s.now()); err != nil {
			return err
		}
		if after := agentRef(first); after != before.FirstAgentID {
			if _, err = r.RealignTurns(ctx, tenant, id, ""); err != nil {
				return err
			}
		}
		if result, err = inboxSettings(ctx, r, tenant, id); err != nil {
			return err
		}
		return r.Audit(ctx, tenant, actor, "messaging.inbox_updated", "inbox", id, map[string]any{
			"before_name": before.Name, "after_name": input.Name, "before_first_agent_id": before.FirstAgentID, "after_first_agent_id": agentRef(first),
			"before_fallback_team_id": before.FallbackTeamID, "after_fallback_team_id": input.FallbackTeamID,
			"before_turn_inactivity_minutes": before.InactivityMinutes, "after_turn_inactivity_minutes": input.InactivityMinutes,
		})
	})
	return result, err
}

// MoveConnection puts a channel connection of the tenant into another inbox; its conversations follow that inbox's
// routing rule from their next customer message, and their turns' dual-written inbox and bot are realigned.
func (s *ReplySettingsService) MoveConnection(ctx context.Context, tenant, actor, inboxID, connection string) (types.InboxSettings, *apperrors.Error) {
	if _, err := uuid.Parse(inboxID); err != nil {
		return types.InboxSettings{}, apperrors.ErrBadRequest(ctx).SetDetail("valid inbox ID required")
	}
	if _, err := uuid.Parse(connection); err != nil {
		return types.InboxSettings{}, apperrors.ErrBadRequest(ctx).SetDetail("valid connection ID required")
	}
	var result types.InboxSettings
	err := s.ownerChange(ctx, tenant, actor, "inbox", func(r repository.ReplySettingsStore) *apperrors.Error {
		if _, err := r.Inbox(ctx, tenant, inboxID); err != nil {
			return err
		}
		from, ok, err := r.ConnectionInbox(ctx, tenant, connection)
		if err != nil {
			return err
		}
		if !ok {
			return apperrors.ErrNotFound(ctx, "connection", "not found or disconnected")
		}
		if from != inboxID {
			if err := r.MoveConnection(ctx, tenant, connection, inboxID); err != nil {
				return err
			}
			if _, err := r.RealignTurns(ctx, tenant, "", connection); err != nil {
				return err
			}
			if err := r.Audit(ctx, tenant, actor, "messaging.inbox_connection_moved", "inbox", inboxID, map[string]any{
				"connection_id": connection, "from_inbox_id": from, "to_inbox_id": inboxID,
			}); err != nil {
				return err
			}
		}
		result, err = inboxSettings(ctx, r, tenant, inboxID)
		return err
	})
	return result, err
}

func agentRef(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

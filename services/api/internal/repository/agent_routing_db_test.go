package repository

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// agentRoutingColumnsMigration adds the routing agent columns and connection_agents (EPIC-013 R3); the conversion
// follows it.
const agentRoutingColumnsMigration = "20261220123822"

type r3Seed struct {
	t      *testing.T
	db     *gorm.DB
	tenant string
	clock  time.Time
}

func (s *r3Seed) tick() time.Time {
	s.clock = s.clock.Add(time.Minute)
	return s.clock
}

func (s *r3Seed) team(name string, isDefault bool) string {
	id := uuid.NewString()
	require.NoError(s.t, s.db.Exec(`INSERT INTO teams (id, tenant_id, name, is_default, created_at, updated_at) VALUES (?, ?, ?, ?, now(), now())`, id, s.tenant, name, isDefault).Error)
	return id
}

// bot stores a bot with its agent as written before R3 (team bots carry their team) and returns the agent ID.
func (s *r3Seed) bot(brain, name, status string, isDefault bool, team any) string {
	bot, agent := uuid.NewString(), uuid.NewString()
	require.NoError(s.t, s.db.Exec(`INSERT INTO bots (id, tenant_id, brain, is_default, settings, name, team_id, agent_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, '{}', ?, ?, ?, now(), now())`, bot, s.tenant, brain, isDefault, name, team, agent).Error)
	require.NoError(s.t, s.db.Exec(`INSERT INTO agents (id, tenant_id, type, kind, bot_id, status, review_policy, created_at, updated_at)
		VALUES (?, ?, 'bot', ?, ?, ?, 'required', now(), now())`, agent, s.tenant, brain, bot, status).Error)
	return agent
}

func (s *r3Seed) human(member string) string {
	id := uuid.NewString()
	require.NoError(s.t, s.db.Exec(`INSERT INTO agents (id, tenant_id, type, kind, member_id, status, review_policy, created_at, updated_at)
		VALUES (?, ?, 'human', 'person', ?, 'active', 'none', now(), now())`, id, s.tenant, member).Error)
	return id
}

// inbox stores an inbox with one connection and returns the connection ID.
func (s *r3Seed) inbox(isDefault bool, first any, fallback string, minutes int) string {
	id := uuid.NewString()
	require.NoError(s.t, s.db.Exec(`INSERT INTO inboxes (id, tenant_id, name, is_default, first_agent_id, fallback_team_id, turn_inactivity_minutes, created_at, updated_at)
		VALUES (?, ?, 'Inbox', ?, ?, ?, ?, ?, ?)`, id, s.tenant, isDefault, first, fallback, minutes, s.tick(), s.clock).Error)
	connection := seedConnection(s.t, s.db, s.tenant, types.ChannelStatusActive)
	require.NoError(s.t, s.db.Exec(`INSERT INTO inbox_connections (tenant_id, inbox_id, connection_id, created_at) VALUES (?, ?, ?, now())`, s.tenant, id, connection).Error)
	return connection
}

type r3Agent struct {
	ID, Type, Kind, Name, TeamID string
	BotID                        *string
	Minutes                      int
	IsDefault                    bool
}

func r3Agents(t *testing.T, db *gorm.DB, tenant string) map[string]r3Agent {
	t.Helper()
	var rows []r3Agent
	require.NoError(t, db.Raw(`SELECT id::text AS id, type, kind, name, team_id::text AS team_id, bot_id::text AS bot_id, session_inactivity_minutes AS minutes, is_default
		FROM agents WHERE tenant_id = ?`, tenant).Scan(&rows).Error)
	result := map[string]r3Agent{}
	for _, row := range rows {
		result[row.ID] = row
	}
	return result
}

// defaultR3Agent reads a tenant's default agent as the R3 conversion left it (before R4 renamed and removed columns).
func defaultR3Agent(t *testing.T, db *gorm.DB, tenant string) r3Agent {
	t.Helper()
	for _, agent := range r3Agents(t, db, tenant) {
		if agent.IsDefault {
			return agent
		}
	}
	t.Fatalf("tenant %s has no default agent", tenant)
	return r3Agent{}
}

// The R3 conversion (plan sections 5.1 and 5.2) maps every inbox to one agent and every connection to its inbox's
// agent: an AI bot agent keeps its id, takes the default inbox's fallback team (else the oldest inbox's) and the
// largest window; a team bot's agent becomes a team agent of its team, same id; an inbox whose first agent is a script
// bot, a person or nobody maps to one new team agent of its fallback team; the default inbox's agent is the default
// agent. A tenant without inboxes gets its default team and a team agent of it as the default agent. The conversion is
// observed right before R4; R4 then keeps every routing agent (bot agents renamed to kind bot) and drops the script
// bot's and the person's agent rows, which no connection routes to.
func TestAgentRoutingConversion(t *testing.T) {
	db, applyUntil := testutil.DatabaseSteps(t, agentRoutingColumnsMigration)
	tenant := seedTenant(t, db, model.TenantStatusActive, "owner", "sale")
	s := &r3Seed{t: t, db: db, tenant: tenant, clock: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)}
	sales, support := s.team("Sales", true), s.team("Support", false)
	owner := s.human("owner")
	ai := s.bot("ai", "Shop AI", "active", true, nil)
	off := s.bot("ai", "Quiet AI", "disabled", false, nil)
	script := s.bot("script", "Script", "active", false, nil)
	teamBot := s.bot("team", "Support staff", "active", false, support)
	c0 := s.inbox(true, ai, sales, 1440)
	c1 := s.inbox(false, ai, support, 2880)
	c2 := s.inbox(false, script, support, 600)
	c3 := s.inbox(false, owner, sales, 120)
	c4 := s.inbox(false, teamBot, support, 300)
	c5 := s.inbox(false, nil, sales, 1440)
	c6 := s.inbox(false, off, support, 60)

	offTenant := seedTenant(t, db, model.TenantStatusActive, "owner-b")
	o := &r3Seed{t: t, db: db, tenant: offTenant, clock: s.clock}
	offSales := o.team("Sales", true)
	o.bot("ai", "Bot", "disabled", true, nil)
	offConnection := o.inbox(true, nil, offSales, 1440)

	bare := seedTenant(t, db, model.TenantStatusActive, "owner-c")

	applyUntil(r4ResetMigration)

	agents := r3Agents(t, db, tenant)
	require.Equal(t, r3Agent{ID: ai, Type: "bot", Kind: "ai", Name: "Shop AI", TeamID: sales, BotID: agents[ai].BotID, Minutes: 2880, IsDefault: true}, agents[ai],
		"an AI bot agent keeps its id, takes the default inbox's team and the largest window, and is the default agent")
	require.Equal(t, support, agents[off].TeamID)
	require.Equal(t, 60, agents[off].Minutes)
	require.Equal(t, "script", agents[script].Kind, "a script bot agent stays, unroutable")
	require.Equal(t, sales, agents[script].TeamID)
	require.Equal(t, r3Agent{ID: teamBot, Type: "team", Kind: "team", Name: "Support staff", TeamID: support, Minutes: 300}, agents[teamBot],
		"a team bot's agent becomes a team agent of its team")
	require.Equal(t, sales, agents[owner].TeamID, "a human agent row belongs to the default team")

	routed := map[string]string{}
	for _, connection := range []string{c0, c1, c2, c3, c4, c5, c6} {
		routed[connection] = connectionAgent(t, db, connection)
	}
	require.Equal(t, ai, routed[c0])
	require.Equal(t, ai, routed[c1])
	require.Equal(t, teamBot, routed[c4])
	require.Equal(t, off, routed[c6])
	supportAgent, salesAgent := agents[routed[c2]], agents[routed[c3]]
	require.Equal(t, r3Agent{ID: supportAgent.ID, Type: "team", Kind: "team", Name: "Support", TeamID: support, Minutes: 600}, supportAgent,
		"a script bot's inbox maps to a new team agent of its fallback team")
	require.Equal(t, r3Agent{ID: salesAgent.ID, Type: "team", Kind: "team", Name: "Sales", TeamID: sales, Minutes: 1440}, salesAgent,
		"a person's inbox and an inbox without a first agent share one team agent of their fallback team, with the largest window")
	require.Equal(t, salesAgent.ID, routed[c5])

	offAgent := defaultR3Agent(t, db, offTenant)
	require.Equal(t, "team", offAgent.Type, "reply mode off: the default agent is a team agent")
	require.Equal(t, offSales, offAgent.TeamID)
	require.Equal(t, offAgent.ID, connectionAgent(t, db, offConnection))

	bareAgent := defaultR3Agent(t, db, bare)
	require.Equal(t, "team", bareAgent.Type, "a tenant without inboxes gets a team agent of its new default team")
	var bareTeam string
	require.NoError(t, db.Raw(`SELECT id FROM teams WHERE tenant_id = ? AND is_default`, bare).Scan(&bareTeam).Error)
	require.Equal(t, bareTeam, bareAgent.TeamID)
	var temp int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM pg_tables WHERE tablename LIKE 'r3_%'`).Scan(&temp).Error)
	require.Zero(t, temp)

	applyUntil("")

	// R4: the routing agents stay with their ids, teams and windows (bot agents now kind bot); the script bot's agent and
	// the person's agent go; every connection still routes where R3 put it.
	var kinds []struct{ ID, Kind string }
	require.NoError(t, db.Raw(`SELECT id::text AS id, kind FROM agents WHERE tenant_id = ?`, tenant).Scan(&kinds).Error)
	got := map[string]string{}
	for _, row := range kinds {
		got[row.ID] = row.Kind
	}
	require.Equal(t, map[string]string{ai: types.AgentKindBot, off: types.AgentKindBot, teamBot: types.AgentKindTeam,
		supportAgent.ID: types.AgentKindTeam, salesAgent.ID: types.AgentKindTeam}, got)
	for _, connection := range []string{c0, c1, c2, c3, c4, c5, c6} {
		require.Equal(t, routed[connection], connectionAgent(t, db, connection), connection)
	}
	require.Equal(t, types.AgentKindTeam, defaultAgent(t, db, offTenant).Kind)
	require.Equal(t, types.AgentKindTeam, defaultAgent(t, db, bare).Kind)
	shop := defaultAgent(t, db, tenant)
	require.Equal(t, ai, shop.ID)
	require.Equal(t, 2880, shop.InactivityMinutes)

	// After the conversion every routing read sees the same: the default agent and the connection agents.
	routing, err := NewMessagingRepository(db).DefaultRouting(context.Background(), tenant)
	require.Nil(t, err)
	require.Equal(t, ai, routing.AgentID)
	require.True(t, routing.BotAgent())
}

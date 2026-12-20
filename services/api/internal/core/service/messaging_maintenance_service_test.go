package service

import (
	"context"
	"testing"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
)

// recordingMaintenance stands in for the command process: it records each cascade request and runs check at the
// moment of the call, so a test can see what the caller had committed by then.
type recordingMaintenance struct {
	realigned [][3]string
	cancelled [][3]string
	check     func()
	err       *apperrors.Error
}

func (m *recordingMaintenance) RealignTurns(_ context.Context, tenant, connection string) (int, *apperrors.Error) {
	m.realigned = append(m.realigned, [3]string{tenant, "", connection})
	if m.check != nil {
		m.check()
	}
	return 0, m.err
}

func (m *recordingMaintenance) CancelPendingIntents(_ context.Context, tenant, connection, reason string) *apperrors.Error {
	m.cancelled = append(m.cancelled, [3]string{tenant, connection, reason})
	if m.check != nil {
		m.check()
	}
	return m.err
}

// With maintenance set, a pause commits the status and leaves the undelivered send alone; the cancellation is then
// requested from the command process, which is the only one that writes conversation tables.
func TestChannelPauseDefersCancellationToMaintenance(t *testing.T) {
	f, s, _ := channelServiceFixture(t)
	ctx := context.Background()
	connected, _ := connectPages(t, s, f.tenant, f.owner, "page-a")
	id := connected[0].ID
	intent := seedIntent(t, f, connected[0])

	statusWhenCalled := ""
	maintenance := &recordingMaintenance{check: func() {
		var conn messagingmodel.Connection
		f.db.Where("id = ?", id).First(&conn)
		statusWhenCalled = conn.Status
	}}
	s.WithMaintenance(maintenance)
	if _, err := s.UpdateFacebookConnection(ctx, f.tenant, f.owner, id, "pause"); err != nil {
		t.Fatal(err)
	}
	if len(maintenance.cancelled) != 1 || maintenance.cancelled[0] != [3]string{f.tenant, id, "connection_paused"} {
		t.Fatalf("cancellation request: %v", maintenance.cancelled)
	}
	if statusWhenCalled != types.ChannelStatusPaused {
		t.Fatalf("the cancellation is requested after the status commits, saw %q", statusWhenCalled)
	}
	var row messagingmodel.OutboundIntent
	f.db.Where("id = ?", intent.ID).First(&row)
	if row.Status != types.IntentPending {
		t.Fatalf("the API must not write the send itself: %s", row.Status)
	}

	// The command process applies it; the send fails and its message reports the reason.
	command := NewTurnMaintenanceService(repository.NewMessagingRepository(f.db))
	if err := command.CancelPendingIntents(ctx, f.tenant, id, "connection_paused"); err != nil {
		t.Fatal(err)
	}
	var message messagingmodel.Message
	f.db.Where("id = ?", intent.MessageID).First(&message)
	f.db.Where("id = ?", intent.ID).First(&row)
	if row.Status != types.IntentCancelled || message.DeliveryStatus != types.DeliveryFailed {
		t.Fatalf("command did not cancel: %s %s", row.Status, message.DeliveryStatus)
	}

	// Repeating the action requests it again, so a retry repairs a request that failed after the commit.
	if _, err := s.UpdateFacebookConnection(ctx, f.tenant, f.owner, id, "pause"); err != nil || len(maintenance.cancelled) != 2 {
		t.Fatalf("retry: %v %d", err, len(maintenance.cancelled))
	}
	// Resuming cancels nothing.
	if _, err := s.UpdateFacebookConnection(ctx, f.tenant, f.owner, id, "resume"); err != nil || len(maintenance.cancelled) != 2 {
		t.Fatalf("resume: %v %d", err, len(maintenance.cancelled))
	}
	// A failed request surfaces to the caller; the committed status stays.
	maintenance.err = apperrors.ErrSystemError(ctx, "command down")
	if _, err := s.UpdateFacebookConnection(ctx, f.tenant, f.owner, id, "pause"); err == nil {
		t.Fatal("a failed cancellation request must be reported")
	}
	var conn messagingmodel.Connection
	f.db.Where("id = ?", id).First(&conn)
	if conn.Status != types.ChannelStatusPaused {
		t.Fatalf("status: %s", conn.Status)
	}
}

// connectionAgentFixture is a tenant in suggest mode with one connected page, a team of the sale and a team agent of
// it: the target of a connection's agent change.
func connectionAgentFixture(t *testing.T) (botFixture, types.ChannelConnection, types.Agent) {
	t.Helper()
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setMode(t, types.ReplyModeSuggest)
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a")
	receiveChannelEvent(t, f, connected[0], "psid-1", "alo")
	memberAgent(t, b, b.sale)
	ctx := context.Background()
	team, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: "Support", MemberIDs: []string{b.sale}})
	if err != nil {
		t.Fatal(err)
	}
	queue, err := b.settings.CreateAgent(ctx, b.tenant, b.owner, types.AgentInput{Kind: types.AgentKindTeam, Name: "Support", TeamID: team.ID})
	if err != nil {
		t.Fatal(err)
	}
	return b, connected[0], queue
}

// Realignment of a connection's agent change is requested once, after the settings commit, and never when the
// settings change is rejected or changes nothing.
func TestSettingsChangeDefersRealignmentToMaintenance(t *testing.T) {
	b, conn, queue := connectionAgentFixture(t)
	ctx := context.Background()
	agentWhenCalled := "unset"
	maintenance := &recordingMaintenance{check: func() {
		b.db.Raw(`SELECT agent_id::text FROM connection_agents WHERE connection_id = ?`, conn.ID).Scan(&agentWhenCalled)
	}}
	settings := NewAgentSettingsService(repository.NewMessagingRepository(b.db)).WithMaintenance(maintenance)
	target := types.ConnectionAgentInput{AgentID: queue.ID}

	// Only the owner changes a connection's agent: a rejected change requests nothing.
	if _, err := settings.SetConnectionAgent(ctx, b.tenant, b.sale, conn.ID, target); err == nil {
		t.Fatal("a member must not change a connection's agent")
	}
	if len(maintenance.realigned) != 0 {
		t.Fatalf("a rejected change requested realignment: %v", maintenance.realigned)
	}
	if _, err := settings.SetConnectionAgent(ctx, b.tenant, b.owner, conn.ID, target); err != nil {
		t.Fatal(err)
	}
	if len(maintenance.realigned) != 1 || maintenance.realigned[0] != [3]string{b.tenant, "", conn.ID} {
		t.Fatalf("realignment request: %v", maintenance.realigned)
	}
	if agentWhenCalled != queue.ID {
		t.Fatalf("the request must follow the commit of the new agent, saw %q", agentWhenCalled)
	}
	// An unchanged agent requests nothing.
	if _, err := settings.SetConnectionAgent(ctx, b.tenant, b.owner, conn.ID, target); err != nil {
		t.Fatal(err)
	}
	if len(maintenance.realigned) != 1 {
		t.Fatalf("an unchanged agent must not be realigned again: %v", maintenance.realigned)
	}
}

// The command-side service refuses an empty scope before touching any turn.
func TestTurnMaintenanceServiceValidatesScope(t *testing.T) {
	f, _, _ := channelServiceFixture(t)
	command := NewTurnMaintenanceService(repository.NewMessagingRepository(f.db))
	if _, err := command.RealignTurns(context.Background(), f.tenant, ""); err == nil {
		t.Fatal("a connection is required")
	}
}

// The public API runs as the restricted role, which cannot write conversation tables. A pause still works because
// the cancellation goes through the command process; without that cascade the same pause is refused by PostgreSQL.
func TestChannelPauseUnderRestrictedRole(t *testing.T) {
	f, _, connector := channelServiceFixture(t)
	app := testutil.AppRoleDatabase(t, f.db)
	ctx := context.Background()
	settings := ChannelSettings{AppID: "app", AllowedOrigins: []string{"http://localhost:3000"}}
	command := NewTurnMaintenanceService(repository.NewMessagingRepository(f.db))
	api := NewChannelService(repository.NewChannelRepository(app), connector, settings).WithMaintenance(command)
	connected, _ := connectPages(t, api, f.tenant, f.owner, "page-a")
	id := connected[0].ID
	intent := seedIntent(t, f, connected[0])

	if _, err := api.UpdateFacebookConnection(ctx, f.tenant, f.owner, id, "pause"); err != nil {
		t.Fatalf("pause as the restricted role: %v", err)
	}
	var row messagingmodel.OutboundIntent
	f.db.Where("id = ?", intent.ID).First(&row)
	if row.Status != types.IntentCancelled {
		t.Fatalf("the command process did not cancel the send: %s", row.Status)
	}

	// Control: the same pause without the cascade writes the intent from the API process and is refused.
	if _, err := api.UpdateFacebookConnection(ctx, f.tenant, f.owner, id, "resume"); err != nil {
		t.Fatal(err)
	}
	second := seedIntent(t, f, connected[0])
	local := NewChannelService(repository.NewChannelRepository(app), connector, settings)
	if _, err := local.UpdateFacebookConnection(ctx, f.tenant, f.owner, id, "pause"); err == nil {
		t.Fatal("the restricted role must not cancel sends itself")
	}
	var refused messagingmodel.OutboundIntent
	if err := f.db.Where("id = ?", second.ID).First(&refused).Error; err != nil {
		t.Fatal(err)
	}
	var conn messagingmodel.Connection
	if err := f.db.Where("id = ?", id).First(&conn).Error; err != nil {
		t.Fatal(err)
	}
	if refused.Status != types.IntentPending || conn.Status != types.ChannelStatusActive {
		t.Fatalf("the refused pause must roll back: intent %s, connection %s", refused.Status, conn.Status)
	}
}

// A bot or inbox change by the restricted role realigns turns through the command process; without it the realignment
// A connection's agent change as the restricted API role: the settings commit and the realignment runs in the
// command process. Without that cascade the API process would update turns itself and is refused by PostgreSQL, and
// the change rolls back.
func TestConnectionAgentChangeUnderRestrictedRole(t *testing.T) {
	b, conn, queue := connectionAgentFixture(t)
	app := testutil.AppRoleDatabase(t, b.db)
	ctx := context.Background()
	bot, _ := b.tenantAgents(t)
	command := NewTurnMaintenanceService(repository.NewMessagingRepository(b.db))
	api := NewAgentSettingsService(repository.NewMessagingRepository(app)).WithMaintenance(command)
	if _, err := api.SetConnectionAgent(ctx, b.tenant, b.owner, conn.ID, types.ConnectionAgentInput{AgentID: queue.ID}); err != nil {
		t.Fatalf("change as the restricted role: %v", err)
	}
	local := NewAgentSettingsService(repository.NewMessagingRepository(app))
	if _, err := local.SetConnectionAgent(ctx, b.tenant, b.owner, conn.ID, types.ConnectionAgentInput{AgentID: bot.ID}); err == nil {
		t.Fatal("the restricted role must not realign turns itself")
	}
	var agent string
	b.db.Raw(`SELECT agent_id::text FROM connection_agents WHERE connection_id = ?`, conn.ID).Scan(&agent)
	if agent != queue.ID {
		t.Fatalf("the refused change must roll back and keep the team agent, got %q", agent)
	}
}

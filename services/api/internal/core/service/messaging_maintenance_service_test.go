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
	cancelled [][3]string
	check     func()
	err       *apperrors.Error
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

// fdConnectionAgentFixture is a tenant whose default bot agent (with review) answers one connected page, with one
// customer conversation on it, and a team agent of a team of the sale: the target of a change of the connection's
// agent.
func fdConnectionAgentFixture(t *testing.T) (botFixture, types.ChannelConnection, types.Agent, types.MessagingThread) {
	t.Helper()
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setAgent(t, setupBotReview)
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a")
	thread := receiveChannelEvent(t, f, connected[0], "psid-1", "alo")
	ctx := context.Background()
	team, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: "Support", MemberIDs: []string{b.sale}})
	if err != nil {
		t.Fatal(err)
	}
	queue, err := b.settings.CreateAgent(ctx, b.tenant, b.owner, types.AgentInput{Kind: types.AgentKindTeam, Name: "Support", TeamID: team.ID})
	if err != nil {
		t.Fatal(err)
	}
	return b, connected[0], queue, thread
}

// A change of a connection's agent touches no conversation table (EPIC-013 R4: the realignment cascade is gone), so
// the public API makes it as the restricted role with no command-process cascade. Existing threads keep their agent,
// state, version and session (D11); only the owner may change it, and only to an agent of the tenant.
func TestConnectionAgentChangeTouchesNoConversation(t *testing.T) {
	b, conn, queue, thread := fdConnectionAgentFixture(t)
	app := testutil.AppRoleDatabase(t, b.db)
	ctx := context.Background()
	before := b.thread(t, thread.ID)
	session := b.turnOf(t, thread.ID)
	if before.State != types.ThreadBot || !session.BotSession() {
		t.Fatalf("setup: the bot handles the conversation: %+v %+v", before, session)
	}
	api := NewAgentSettingsService(repository.NewMessagingRepository(app))
	target := types.ConnectionAgentInput{AgentID: queue.ID}

	// Only the owner, and only to an agent of this tenant.
	if _, err := api.SetConnectionAgent(ctx, b.tenant, b.sale, conn.ID, target); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("a member changed a connection's agent: %v", err)
	}
	otherAgent := scanID(t, b, `SELECT id FROM agents WHERE tenant_id = ? AND is_default`, b.other)
	if _, err := api.SetConnectionAgent(ctx, b.tenant, b.owner, conn.ID, types.ConnectionAgentInput{AgentID: otherAgent}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("another tenant's agent: %v", err)
	}
	if _, err := api.SetConnectionAgent(ctx, b.other, b.owner, conn.ID, types.ConnectionAgentInput{AgentID: otherAgent}); err == nil || err.GetHttpStatus() != 404 {
		t.Fatalf("another tenant's connection: %v", err)
	}

	changed, err := api.SetConnectionAgent(ctx, b.tenant, b.owner, conn.ID, target)
	if err != nil || changed.ID != queue.ID {
		t.Fatalf("change as the restricted role: %+v %v", changed, err)
	}
	var agent string
	b.db.Raw(`SELECT agent_id::text FROM connection_agents WHERE connection_id = ?`, conn.ID).Scan(&agent)
	if agent != queue.ID || auditCount(t, b.db, b.tenant, conn.ID, "messaging.connection_agent_changed") != 1 {
		t.Fatalf("the connection's agent: %q", agent)
	}
	after := b.thread(t, thread.ID)
	if after.AgentID != before.AgentID || after.State != before.State || after.Version != before.Version {
		t.Fatalf("the change moved the thread: %+v -> %+v", before, after)
	}
	if current := b.turnOf(t, thread.ID); current.ID != session.ID || current.Version != session.Version || !current.Open() {
		t.Fatalf("the change touched the session: %+v -> %+v", session, current)
	}
	// An unchanged agent records nothing.
	if _, err := api.SetConnectionAgent(ctx, b.tenant, b.owner, conn.ID, target); err != nil || auditCount(t, b.db, b.tenant, conn.ID, "messaging.connection_agent_changed") != 1 {
		t.Fatalf("an unchanged agent: %v", err)
	}
}

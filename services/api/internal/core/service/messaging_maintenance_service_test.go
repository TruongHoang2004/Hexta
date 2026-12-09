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

func (m *recordingMaintenance) RealignTurns(_ context.Context, tenant, inbox, connection string) (int, *apperrors.Error) {
	m.realigned = append(m.realigned, [3]string{tenant, inbox, connection})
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

// Realignment of a bot or inbox change is requested once, after the settings commit, and never when the settings
// change is rejected.
func TestSettingsChangeDefersRealignmentToMaintenance(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	ctx := context.Background()
	b.customer(t, "c1", "alo")
	inbox := scanID(t, b, `SELECT id FROM inboxes WHERE tenant_id = ? AND is_default`, b.tenant)
	team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)

	firstAgentWhenCalled := "unset"
	maintenance := &recordingMaintenance{check: func() {
		var first *string
		b.db.Raw(`SELECT first_agent_id::text FROM inboxes WHERE id = ?`, inbox).Scan(&first)
		if first == nil {
			firstAgentWhenCalled = ""
		} else {
			firstAgentWhenCalled = *first
		}
	}}
	settings := NewReplySettingsService(repository.NewMessagingRepository(b.db)).WithMaintenance(maintenance)

	// Only the owner changes inboxes: a rejected change requests nothing.
	if _, err := settings.UpdateInbox(ctx, b.tenant, b.sale, inbox, types.InboxInput{Name: "Default", FallbackTeamID: team}); err == nil {
		t.Fatal("a member must not change an inbox")
	}
	if len(maintenance.realigned) != 0 {
		t.Fatalf("a rejected change requested realignment: %v", maintenance.realigned)
	}
	// Bot off through the inbox changes its first agent: one request, after the commit.
	if _, err := settings.UpdateInbox(ctx, b.tenant, b.owner, inbox, types.InboxInput{Name: "Default", FallbackTeamID: team}); err != nil {
		t.Fatal(err)
	}
	if len(maintenance.realigned) != 1 || maintenance.realigned[0] != [3]string{b.tenant, inbox, ""} {
		t.Fatalf("realignment request: %v", maintenance.realigned)
	}
	if firstAgentWhenCalled != "" {
		t.Fatalf("the request must follow the commit of the new bot setting, saw %q", firstAgentWhenCalled)
	}
	// Unchanged settings request nothing.
	if _, err := settings.UpdateInbox(ctx, b.tenant, b.owner, inbox, types.InboxInput{Name: "Default", FallbackTeamID: team}); err != nil {
		t.Fatal(err)
	}
	if len(maintenance.realigned) != 1 {
		t.Fatalf("an unchanged bot must not be realigned again: %v", maintenance.realigned)
	}
}

// The command-side service refuses an ambiguous or empty scope before touching any turn.
func TestTurnMaintenanceServiceValidatesScope(t *testing.T) {
	f, _, _ := channelServiceFixture(t)
	command := NewTurnMaintenanceService(repository.NewMessagingRepository(f.db))
	ctx := context.Background()
	if _, err := command.RealignTurns(ctx, f.tenant, "", ""); err == nil {
		t.Fatal("a scope is required")
	}
	if _, err := command.RealignTurns(ctx, f.tenant, "a", "b"); err == nil {
		t.Fatal("exactly one scope is allowed")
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
// would write turns from the API process and is refused.
func TestInboxBotChangeUnderRestrictedRole(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	app := testutil.AppRoleDatabase(t, b.db)
	ctx := context.Background()
	b.customer(t, "c1", "alo")
	inbox := scanID(t, b, `SELECT id FROM inboxes WHERE tenant_id = ? AND is_default`, b.tenant)
	team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
	bot := scanID(t, b, `SELECT id FROM bots WHERE tenant_id = ? AND is_default`, b.tenant)
	off := types.InboxInput{Name: "Default", FallbackTeamID: team}
	on := types.InboxInput{Name: "Default", BotID: bot, FallbackTeamID: team}

	command := NewTurnMaintenanceService(repository.NewMessagingRepository(b.db))
	api := NewReplySettingsService(repository.NewMessagingRepository(app)).WithMaintenance(command)
	if _, err := api.UpdateInbox(ctx, b.tenant, b.owner, inbox, off); err != nil {
		t.Fatalf("bot off as the restricted role: %v", err)
	}
	if _, err := api.UpdateInbox(ctx, b.tenant, b.owner, inbox, on); err != nil {
		t.Fatalf("bot on as the restricted role: %v", err)
	}

	// Control: without the cascade the API process would update turns itself and is refused.
	local := NewReplySettingsService(repository.NewMessagingRepository(app))
	if _, err := local.UpdateInbox(ctx, b.tenant, b.owner, inbox, off); err == nil {
		t.Fatal("the restricted role must not realign turns itself")
	}
	var first *string
	b.db.Raw(`SELECT first_agent_id::text FROM inboxes WHERE id = ?`, inbox).Scan(&first)
	if first == nil {
		t.Fatal("the refused change must roll back and leave the bot on")
	}
}

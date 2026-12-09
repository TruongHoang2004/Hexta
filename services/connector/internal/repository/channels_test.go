package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/service"
	"github.com/google/uuid"
)

func TestChannelAndGrantFollowTheConnection(t *testing.T) {
	s, channels, _, c := channelFixture(t)
	ctx := context.Background()
	channelID := events.ChannelID(c.TenantID, c.Platform, c.AccountID)
	grant := func() (token string, version int64, linked bool) {
		var sealed []byte
		var key int
		var seal string
		err := s.Pool.QueryRow(ctx, `SELECT g.access_ciphertext,g.key_version,g.seal_context,g.version FROM connector.channels ch
			JOIN connector.grants g ON g.id=ch.grant_id WHERE ch.id=$1`, channelID).Scan(&sealed, &key, &seal, &version)
		if err != nil {
			return "", 0, false
		}
		plain, err := channels.Sealer.Open(sealed, key, []byte(seal))
		if err != nil {
			t.Fatal("grant must open with its seal context", err)
		}
		return string(plain), version, true
	}
	exists := func() (n int) {
		if err := s.Pool.QueryRow(ctx, "SELECT count(*) FROM connector.channels WHERE id=$1", channelID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	connect := func() {
		t.Helper()
		session, err := channels.Exchange(ctx, "facebook", "code", "https://app.example/cb")
		if err != nil {
			t.Fatal(err)
		}
		c.OAuthSessionID, c.Enabled, c.UnsubscribeOnDisable = session.OAuthSessionID, true, false
		if _, err := channels.Upsert(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	// The Go and SQL derivations of the channel ID agree (the lookups below use the Go one).
	c.Version++
	connect()
	if token, version, ok := grant(); !ok || token != "page-token" || version != 1 {
		t.Fatal("connect must store a grant", ok, version)
	}
	c.Version, c.OAuthSessionID, c.Enabled = c.Version+1, "", false
	if _, err := channels.Upsert(ctx, c); err != nil {
		t.Fatal(err)
	}
	if _, version, ok := grant(); !ok || version != 1 {
		t.Fatal("pause keeps the grant unchanged", ok, version)
	}
	c.Version, c.UnsubscribeOnDisable = c.Version+1, true
	if _, err := channels.Upsert(ctx, c); err != nil {
		t.Fatal(err)
	}
	var grants int
	if err := s.Pool.QueryRow(ctx, "SELECT count(*) FROM connector.grants WHERE tenant_id=$1", c.TenantID).Scan(&grants); err != nil || grants != 0 {
		t.Fatal("disconnect must delete the token", grants, err)
	}
	if exists() != 1 {
		t.Fatal("the channel outlives disconnect")
	}
	// Reconnect creates a new connection ID for the same channel.
	c.ID, c.Version = uuid.NewString(), 1
	connect()
	if _, _, ok := grant(); !ok || exists() != 1 {
		t.Fatal("reconnect must reuse the channel")
	}
}

// SyncChannels covers connections written by a connector that did not know about grants.
func TestSyncChannelsBackfillsAndRepairs(t *testing.T) {
	s, _, _, c := channelFixture(t)
	ctx := context.Background()
	channelID := events.ChannelID(c.TenantID, c.Platform, c.AccountID)
	count := func(table string) (n int) {
		if err := s.Pool.QueryRow(ctx, "SELECT count(*) FROM connector."+table+" WHERE tenant_id=$1", c.TenantID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.Pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("DELETE FROM connector.channels WHERE id=$1", channelID)
	exec("UPDATE connector.connections SET credential_ciphertext='\\x01',key_version=1 WHERE id=$1", c.ID)
	for range 2 {
		if err := s.SyncChannels(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if count("channels") != 1 || count("grants") != 1 {
		t.Fatal("backfill", count("channels"), count("grants"))
	}
	exec("UPDATE connector.connections SET credential_ciphertext=NULL,key_version=NULL WHERE id=$1", c.ID)
	if err := s.SyncChannels(ctx); err != nil {
		t.Fatal(err)
	}
	if count("grants") != 0 || count("channels") != 1 {
		t.Fatal("a wiped connection must not keep a token")
	}
}

// inspectingPage is the fake Page platform that can also report permissions.
type inspectingPage struct {
	fakePage
	scopes []string
	err    error
}

func (p inspectingPage) Permissions(context.Context, string, string) ([]string, error) {
	return p.scopes, p.err
}

func TestNewTokenRecordsPermissionsAndFailureDoesNotBlockConnect(t *testing.T) {
	s, channels, provider, c := channelFixture(t)
	ctx := context.Background()
	connect := func(p inspectingPage) service.UpsertResult {
		t.Helper()
		registry, err := plugin.NewRegistry(p)
		if err != nil {
			t.Fatal(err)
		}
		channels.Platforms = registry
		session, err := channels.Exchange(ctx, "facebook", "code", "https://app.example/cb")
		if err != nil {
			t.Fatal(err)
		}
		c.Version, c.OAuthSessionID = c.Version+1, session.OAuthSessionID
		result, err := channels.Upsert(ctx, c)
		if err != nil || !result.Subscribed {
			t.Fatal(result, err)
		}
		return result
	}
	stored := func() (scopes []string) {
		if err := s.Pool.QueryRow(ctx, "SELECT scopes FROM connector.grants WHERE tenant_id=$1", c.TenantID).Scan(&scopes); err != nil {
			t.Fatal(err)
		}
		return scopes
	}
	page := fakePage{provider, c.AppID}
	if r := connect(inspectingPage{fakePage: page, scopes: []string{"pages_manage_posts"}}); len(r.Scopes) != 1 || len(stored()) != 1 {
		t.Fatal("permissions must be recorded", r.Scopes, stored())
	}
	// A newer token whose permissions cannot be read keeps messaging working and records none.
	if r := connect(inspectingPage{fakePage: page, err: errors.New("down")}); r.Scopes != nil || len(stored()) != 0 {
		t.Fatal("stale permissions must not survive", r.Scopes, stored())
	}
}

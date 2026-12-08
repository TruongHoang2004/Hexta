package service

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

func TestPostingAccessFollowsGrantedPermissions(t *testing.T) {
	f, s, connector := channelServiceFixture(t)
	ctx := context.Background()
	publishing := func() string {
		t.Helper()
		list, err := s.ListConnections(ctx, f.tenant, f.owner, "")
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		return list[0].Publishing
	}
	scopesAsked := func() string {
		start, err := s.StartFacebookOAuth(ctx, f.tenant, f.owner, channelRedirect)
		if err != nil {
			t.Fatal(err)
		}
		u, _ := url.Parse(start.AuthURL)
		return u.Query().Get("scope")
	}
	// Off: Meta is not asked for posting permissions and nothing is reported.
	if strings.Contains(scopesAsked(), "pages_manage_posts") {
		t.Fatal("asked while off")
	}
	connected, _ := connectPages(t, s, f.tenant, f.owner, "page-a")
	if publishing() != "" {
		t.Fatal("reported while off")
	}
	s.settings.PublishingEnabled = true
	if asked := scopesAsked(); !strings.Contains(asked, "pages_manage_posts") || !strings.Contains(asked, "pages_messaging") {
		t.Fatal("must ask for both", asked)
	}
	if publishing() != types.PublishingNotGranted {
		t.Fatal("existing connection has no posting access")
	}
	for _, c := range []struct {
		scopes []string
		want   string
	}{
		{[]string{"pages_messaging", "pages_manage_posts"}, types.PublishingNotGranted},
		{[]string{"pages_messaging", "pages_manage_posts", "pages_read_engagement"}, types.PublishingActive},
		{nil, types.PublishingNotGranted},
		{[]string{"pages_manage_posts", "pages_read_engagement"}, types.PublishingActive},
	} {
		connector.scopes = c.scopes
		again, _ := connectPages(t, s, f.tenant, f.owner, "page-a")
		if again[0].Publishing != c.want || publishing() != c.want || again[0].Status != types.ChannelStatusActive {
			t.Fatal(c.scopes, again[0].Publishing, again[0].Status)
		}
	}
	// Pausing messaging leaves posting access; disconnecting removes it.
	paused, err := s.UpdateConnection(ctx, f.tenant, f.owner, connected[0].ID, types.ChannelActionPause, "")
	if err != nil || paused.Publishing != types.PublishingActive {
		t.Fatal("pause", err)
	}
	if _, err := s.UpdateConnection(ctx, f.tenant, f.owner, connected[0].ID, types.ChannelActionDisconnect, ""); err != nil {
		t.Fatal(err)
	}
	var scopes string
	if err := f.db.Raw("SELECT granted_scopes FROM channels WHERE tenant_id = ?", f.tenant).Scan(&scopes).Error; err != nil || scopes != "" {
		t.Fatal("disconnect must clear permissions", scopes, err)
	}
}

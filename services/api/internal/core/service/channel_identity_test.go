package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

// A channel is the platform account itself: reconnecting makes a new connection for the same channel.
func TestChannelSurvivesReconnect(t *testing.T) {
	f, s, _ := channelServiceFixture(t)
	first, _ := connectPages(t, s, f.tenant, f.owner, "page-a")
	if _, err := s.UpdateFacebookConnection(context.Background(), f.tenant, f.owner, first[0].ID, "disconnect"); err != nil {
		t.Fatal(err)
	}
	second, _ := connectPages(t, s, f.tenant, f.owner, "page-a")
	if second[0].ID == first[0].ID {
		t.Fatal("reconnect must create a new connection")
	}
	want := events.ChannelID(f.tenant, types.ChannelPlatformFacebook, "page-a")
	var channels, linked int64
	if err := f.db.Raw("SELECT count(*) FROM channels WHERE tenant_id = ? AND id = ? AND account_name = 'Shop A'", f.tenant, want).Scan(&channels).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Raw("SELECT count(*) FROM messaging_connections WHERE tenant_id = ? AND channel_id = ?", f.tenant, want).Scan(&linked).Error; err != nil {
		t.Fatal(err)
	}
	if channels != 1 || linked != 2 {
		t.Fatal("one channel shared by both connections", channels, linked)
	}
}

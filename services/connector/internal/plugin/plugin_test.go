package plugin_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/plugintest"
)

type declares struct{ d plugin.Descriptor }

func (p declares) Describe() plugin.Descriptor { return p.d }

func TestRegistryRefusesWhatIsNotImplemented(t *testing.T) {
	for name, d := range map[string]plugin.Descriptor{
		"webhook":    {Platform: "x", Webhook: plugin.WebhookPerChannel},
		"fetch":      {Platform: "x", Fetch: true},
		"messaging":  {Platform: "x", Messaging: &plugin.MessagingSpec{}},
		"publishing": {Platform: "x", Publishing: &plugin.PublishingSpec{}},
		"refresh":    {Platform: "x", Auth: plugin.AuthOAuthRefresh},
		"oauth":      {Platform: "x", Auth: plugin.AuthOAuthCode},
		"token":      {Platform: "x", Auth: plugin.AuthStaticToken},
		"url":        {Platform: "x", Auth: plugin.AuthURLToken},
	} {
		if _, err := plugin.NewRegistry(declares{d}); !errors.Is(err, plugin.ErrUnsupported) {
			t.Fatal(name, "must be refused", err)
		}
	}
	p := declares{plugin.Descriptor{Platform: "x"}}
	if _, err := plugin.NewRegistry(p, p); err == nil {
		t.Fatal("duplicate")
	}
	var none *plugin.Registry
	if _, err := none.Webhook("x"); err == nil || len(none.Platforms()) != 0 || none.ValidConnection("x", plugin.ConnectionConfig{}) {
		t.Fatal("nil registry must know nothing")
	}
}

// The fake is a publish-only platform with expiring tokens: the shape Facebook does not exercise.
func TestPublishOnlyPlatform(t *testing.T) {
	fake := &plugintest.Publisher{}
	plugintest.Run(t, fake)
	r, err := plugin.NewRegistry(fake)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Senders()) != 0 {
		t.Fatal("publish-only platform must not send messages")
	}
	if _, err := r.Webhook("fake"); err == nil {
		t.Fatal("publish-only platform has no webhook")
	}
	publisher, err := r.Publisher("fake")
	if err != nil {
		t.Fatal(err)
	}
	ctx, credential := context.Background(), plugin.PublishCredential{AccountID: "a", Token: "t"}
	draft := plugin.PublishDraft{Format: "video", Media: []plugin.OutboundMedia{{Kind: "video", URL: "https://example.invalid/v"}}}
	state, wait, err := publisher.Prepare(ctx, credential, draft, nil)
	if err != nil || wait != time.Second {
		t.Fatal("first prepare must ask to wait", wait, err)
	}
	if state, wait, err = publisher.Prepare(ctx, credential, draft, state); err != nil || wait != 0 {
		t.Fatal("second prepare", wait, err)
	}
	committed, err := publisher.Commit(ctx, credential, draft, state)
	if err != nil || !committed.Pending {
		t.Fatal("commit", committed, err)
	}
	done, err := publisher.Poll(ctx, credential, committed)
	if err != nil || done.Pending || done.ExternalID == "" || fake.Commits != 1 {
		t.Fatal("poll", done, err)
	}
}

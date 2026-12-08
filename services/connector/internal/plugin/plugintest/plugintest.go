// Package plugintest holds the contract every platform plugin must pass, and a fake publishing platform.
package plugintest

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

// Run checks the rules that hold for every plugin. Plugin tests must call it.
func Run(t *testing.T, p plugin.Plugin) {
	t.Helper()
	if _, err := plugin.NewRegistry(p); err != nil {
		t.Fatal("descriptor declares more than the plugin implements:", err)
	}
	d := p.Describe()
	if d.Platform == "" || len(d.ChannelKinds) == 0 || d.Auth == "" {
		t.Fatal("descriptor needs a platform, channel kinds and an auth kind", d)
	}
	if d.Messaging == nil && d.Publishing == nil {
		t.Fatal("a platform must offer messaging or publishing")
	}
	if w, ok := p.(plugin.Webhook); ok && d.Webhook != plugin.WebhookNone {
		if w.SignatureHeader() == "" || w.Verify([]byte("{}"), "", nil) == nil {
			t.Fatal("webhooks must name their header and refuse a missing secret")
		}
	}
	if d.Publishing != nil {
		seen := map[string]bool{}
		for _, f := range d.Publishing.Formats {
			if f.Format == "" || seen[f.Format] || f.MinMedia > f.MaxMedia {
				t.Fatal("invalid format", f)
			}
			seen[f.Format] = true
		}
		if len(seen) == 0 || len(p.(plugin.Publisher).Validate(plugin.PublishDraft{Format: "no-such-format"})) == 0 {
			t.Fatal("a publisher needs formats and must refuse unknown ones")
		}
	}
}

// Publisher is a publish-only platform with refreshable tokens, asynchronous preparation and processing.
type Publisher struct{ Commits int }

func (*Publisher) Describe() plugin.Descriptor {
	return plugin.Descriptor{Platform: "fake", ChannelKinds: []string{"creator"}, Auth: plugin.AuthOAuthRefresh,
		Publishing: &plugin.PublishingSpec{Formats: []plugin.FormatSpec{{Format: "video", MaxText: 100, MinMedia: 1, MaxMedia: 1, MediaKinds: []string{"video"}}}}}
}

func (*Publisher) Refresh(_ context.Context, current plugin.Tokens) (plugin.Tokens, error) {
	return plugin.Tokens{Access: current.Access + "+", Refresh: current.Refresh + "+", AccessExpiresAt: time.Now().Add(time.Hour)}, nil
}

func (*Publisher) Validate(d plugin.PublishDraft) []plugin.PublishIssue {
	if d.Format != "video" {
		return []plugin.PublishIssue{{Field: "format", Code: "unsupported"}}
	}
	return nil
}

func (*Publisher) Prepare(_ context.Context, _ plugin.PublishCredential, _ plugin.PublishDraft, state plugin.PublishState) (plugin.PublishState, time.Duration, error) {
	if state["container"] == "" {
		return plugin.PublishState{"container": "c1"}, time.Second, nil
	}
	return state, 0, nil
}

func (p *Publisher) Commit(_ context.Context, _ plugin.PublishCredential, _ plugin.PublishDraft, state plugin.PublishState) (plugin.PublishResult, error) {
	p.Commits++
	return plugin.PublishResult{State: state, Pending: true, RetryAfter: time.Second}, nil
}

func (*Publisher) Poll(_ context.Context, _ plugin.PublishCredential, committed plugin.PublishResult) (plugin.PublishResult, error) {
	committed.Pending, committed.ExternalID = false, "post-1"
	return committed, nil
}

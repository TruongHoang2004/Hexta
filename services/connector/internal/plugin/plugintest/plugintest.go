// Package plugintest holds the contract every platform plugin must pass.
package plugintest

import (
	"testing"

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
	if d.Messaging == nil {
		t.Fatal("a platform must offer messaging")
	}
	if w, ok := p.(plugin.Webhook); ok && d.Webhook != plugin.WebhookNone {
		if w.SignatureHeader() == "" || w.Verify([]byte("{}"), "", nil) == nil {
			t.Fatal("webhooks must name their header and refuse a missing secret")
		}
	}
}

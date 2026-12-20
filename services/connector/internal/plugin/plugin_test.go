package plugin_test

import (
	"errors"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

type declares struct{ d plugin.Descriptor }

func (p declares) Describe() plugin.Descriptor { return p.d }

func TestRegistryRefusesWhatIsNotImplemented(t *testing.T) {
	for name, d := range map[string]plugin.Descriptor{
		"webhook":   {Platform: "x", Webhook: plugin.WebhookPerChannel},
		"fetch":     {Platform: "x", Fetch: true},
		"messaging": {Platform: "x", Messaging: &plugin.MessagingSpec{}},
		"refresh":   {Platform: "x", Auth: plugin.AuthOAuthRefresh},
		"oauth":     {Platform: "x", Auth: plugin.AuthOAuthCode},
		"token":     {Platform: "x", Auth: plugin.AuthStaticToken},
		"url":       {Platform: "x", Auth: plugin.AuthURLToken},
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

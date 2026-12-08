package facebook_test

import (
	"testing"

	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/facebook"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/plugintest"
)

func TestPluginContract(t *testing.T) { plugintest.Run(t, facebook.FacebookPlugin{}) }

package testplatform_test

import (
	"testing"

	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/plugintest"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/testplatform"
)

func TestPluginContract(t *testing.T) { plugintest.Run(t, testplatform.Plugin{}) }

package telegram_test

import (
	"testing"

	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/plugintest"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/telegram"
)

func TestPluginContract(t *testing.T) { plugintest.Run(t, telegram.TelegramPlugin{}) }

package bootstrap

import (
	"errors"
	"strconv"
	"strings"

	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/testplatform"
)

// TestPlatformFromEnv reads TEST_PLATFORM_ENABLED (default off) and TEST_PLATFORM_ALLOW_LOOPBACK (default off, local
// development only). It returns nil when the test platform is disabled: its routes, verification and sends are then
// refused. Enabling it lets owners make the connector call URLs they choose, through the address guard.
func TestPlatformFromEnv(getenv func(string) string) (*testplatform.Client, error) {
	flag := func(key string) (bool, error) {
		value := strings.TrimSpace(getenv(key))
		if value == "" {
			return false, nil
		}
		on, err := strconv.ParseBool(value)
		if err != nil {
			return false, errors.New(key + " must be true or false")
		}
		return on, nil
	}
	enabled, err := flag("TEST_PLATFORM_ENABLED")
	if err != nil {
		return nil, err
	}
	loopback, err := flag("TEST_PLATFORM_ALLOW_LOOPBACK")
	if err != nil || !enabled {
		return nil, err
	}
	return testplatform.NewClient(testplatform.Guard{AllowLoopback: loopback}), nil
}

package bootstrap

import "testing"

func TestTestPlatformFromEnv(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}
	for _, values := range []map[string]string{{}, {"TEST_PLATFORM_ENABLED": "false"}, {"TEST_PLATFORM_ALLOW_LOOPBACK": "true"}} {
		if client, err := TestPlatformFromEnv(env(values)); err != nil || client != nil {
			t.Fatal("test platform must be off by default", values, err)
		}
	}
	client, err := TestPlatformFromEnv(env(map[string]string{"TEST_PLATFORM_ENABLED": "true"}))
	if err != nil || client == nil || client.Guard.AllowLoopback {
		t.Fatal("enabled without loopback", err)
	}
	client, err = TestPlatformFromEnv(env(map[string]string{"TEST_PLATFORM_ENABLED": "1", "TEST_PLATFORM_ALLOW_LOOPBACK": "true"}))
	if err != nil || client == nil || !client.Guard.AllowLoopback {
		t.Fatal("enabled with loopback", err)
	}
	for _, values := range []map[string]string{{"TEST_PLATFORM_ENABLED": "yes"}, {"TEST_PLATFORM_ENABLED": "true", "TEST_PLATFORM_ALLOW_LOOPBACK": "maybe"}} {
		if _, err := TestPlatformFromEnv(env(values)); err == nil {
			t.Fatal("invalid flag accepted", values)
		}
	}
}

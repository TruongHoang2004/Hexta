package bootstrap

import "testing"

func TestRoleFromEnv(t *testing.T) {
	for value, want := range map[string]string{"": RoleAll, "all": RoleAll, "http": RoleHTTP, "worker": RoleWorker} {
		t.Setenv("CONNECTOR_ROLE", value)
		if got, err := RoleFromEnv(); err != nil || got != want {
			t.Fatalf("%q: %q %v", value, got, err)
		}
	}
	t.Setenv("CONNECTOR_ROLE", "both")
	if _, err := RoleFromEnv(); err == nil {
		t.Fatal("an unknown role is refused")
	}
}

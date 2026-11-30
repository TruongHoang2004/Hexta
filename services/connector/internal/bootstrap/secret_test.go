package bootstrap

import (
	"errors"
	"strings"
	"testing"
)

func TestLoadSecret(t *testing.T) {
	files := map[string]string{"/run/secrets/s": "file-value-0123456789\n", "/run/secrets/short": "abc"}
	readFile := func(path string) ([]byte, error) {
		if v, ok := files[path]; ok {
			return []byte(v), nil
		}
		return nil, errors.New("no such file")
	}
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
		err  string
	}{
		"env value wins over file": {env: map[string]string{"S": " env-value-0123456789 ", "S_FILE": "/run/secrets/s"}, want: "env-value-0123456789"},
		"file fallback":            {env: map[string]string{"S_FILE": "/run/secrets/s"}, want: "file-value-0123456789"},
		"blank env uses file":      {env: map[string]string{"S": "  ", "S_FILE": "/run/secrets/s"}, want: "file-value-0123456789"},
		"missing":                  {env: map[string]string{}, err: "missing secret S"},
		"unreadable file":          {env: map[string]string{"S_FILE": "/nope"}, err: "unreadable secret file for S"},
		"too short env":            {env: map[string]string{"S": "short"}, err: "shorter than 16"},
		"too short file":           {env: map[string]string{"S_FILE": "/run/secrets/short"}, err: "shorter than 16"},
	} {
		got, err := LoadSecret(func(k string) string { return tc.env[k] }, readFile, "S")
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) || strings.Contains(err.Error(), "/run/secrets") {
				t.Errorf("%s: want error %q without path, got %v", name, tc.err, err)
			}
			continue
		}
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
}

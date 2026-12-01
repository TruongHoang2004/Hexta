package bootstrap

import (
	"errors"
	"strings"
)

// LoadSecret (copied from the connector's bootstrap) returns the secret named name: the value of the environment variable name when it is set (for example
// from the production .env), otherwise the contents of the file named by name+"_FILE" (Docker secrets, local demo).
// Surrounding whitespace is trimmed and a value shorter than 16 characters is rejected. Errors never include the
// value or the file path.
func LoadSecret(getenv func(string) string, readFile func(string) ([]byte, error), name string) ([]byte, error) {
	value := strings.TrimSpace(getenv(name))
	if value == "" {
		path := getenv(name + "_FILE")
		if path == "" {
			return nil, errors.New("missing secret " + name + " (set " + name + " or " + name + "_FILE)")
		}
		content, err := readFile(path)
		if err != nil {
			return nil, errors.New("unreadable secret file for " + name)
		}
		value = strings.TrimSpace(string(content))
	}
	if len(value) < 16 {
		return nil, errors.New("invalid secret " + name + ": shorter than 16 characters")
	}
	return []byte(value), nil
}

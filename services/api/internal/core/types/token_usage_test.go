package types

import "testing"

func TestTokenUsageBounded(t *testing.T) {
	for name, tc := range map[string]struct{ in, want TokenUsage }{
		"normal":            {TokenUsage{100, 20, 40}, TokenUsage{100, 20, 40}},
		"negative":          {TokenUsage{-1, -2, -3}, TokenUsage{}},
		"cached above in":   {TokenUsage{100, 20, 150}, TokenUsage{100, 20, 100}},
		"beyond any window": {TokenUsage{MaxTokenUsage + 1, MaxTokenUsage * 2, 5}, TokenUsage{MaxTokenUsage, MaxTokenUsage, 5}},
		"zero":              {TokenUsage{}, TokenUsage{}},
	} {
		if got := tc.in.Bounded(); got != tc.want {
			t.Errorf("%s: got %+v want %+v", name, got, tc.want)
		}
	}
}

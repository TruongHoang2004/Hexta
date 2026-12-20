package dto_test

import (
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/validator"
	"github.com/google/uuid"
)

// A team request names its members by user ID (member_ids, EPIC-013 R2) or by agent ID (agent_ids): at least one list,
// 1–500 entries, user IDs non-empty and at most 255 characters, agent IDs UUIDs.
func TestTeamRequestValidation(t *testing.T) {
	v := validator.NewValidator()
	cases := map[string]struct {
		input dto.TeamRequest
		ok    bool
	}{
		"member ids":                         {dto.TeamRequest{Name: "Shop", MemberIDs: []string{"sale"}}, true},
		"agent ids":                          {dto.TeamRequest{Name: "Shop", AgentIDs: []string{uuid.NewString()}}, true},
		"both":                               {dto.TeamRequest{Name: "Shop", MemberIDs: []string{"sale"}, AgentIDs: []string{uuid.NewString()}}, true},
		"neither":                            {dto.TeamRequest{Name: "Shop"}, false},
		"empty member id":                    {dto.TeamRequest{Name: "Shop", MemberIDs: []string{""}}, false},
		"long member id":                     {dto.TeamRequest{Name: "Shop", MemberIDs: []string{strings.Repeat("a", 256)}}, false},
		"malformed agent id":                 {dto.TeamRequest{Name: "Shop", AgentIDs: []string{"sale"}}, false},
		"malformed agent id besides members": {dto.TeamRequest{Name: "Shop", MemberIDs: []string{"sale"}, AgentIDs: []string{"x"}}, false},
		"no name":                            {dto.TeamRequest{MemberIDs: []string{"sale"}}, false},
	}
	for name, c := range cases {
		if err := v.Struct(c.input); (err == nil) != c.ok {
			t.Errorf("%s: valid=%v, err=%v", name, c.ok, err)
		}
	}
}

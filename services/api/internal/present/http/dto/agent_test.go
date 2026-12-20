package dto_test

import (
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/validator"
	"github.com/google/uuid"
)

// A team request names its members by user ID (member_ids, EPIC-013 R2; agent_ids are gone with human agents in R4):
// 1–500 entries, each non-empty and at most 255 characters.
func TestTeamRequestValidation(t *testing.T) {
	v := validator.NewValidator()
	many := make([]string, 501)
	for i := range many {
		many[i] = "m"
	}
	cases := map[string]struct {
		input dto.TeamRequest
		ok    bool
	}{
		"member ids":      {dto.TeamRequest{Name: "Shop", MemberIDs: []string{"sale"}}, true},
		"no members":      {dto.TeamRequest{Name: "Shop"}, false},
		"empty list":      {dto.TeamRequest{Name: "Shop", MemberIDs: []string{}}, false},
		"too many":        {dto.TeamRequest{Name: "Shop", MemberIDs: many}, false},
		"empty member id": {dto.TeamRequest{Name: "Shop", MemberIDs: []string{""}}, false},
		"long member id":  {dto.TeamRequest{Name: "Shop", MemberIDs: []string{strings.Repeat("a", 256)}}, false},
		"no name":         {dto.TeamRequest{MemberIDs: []string{"sale"}}, false},
	}
	for name, c := range cases {
		if err := v.Struct(c.input); (err == nil) != c.ok {
			t.Errorf("%s: valid=%v, err=%v", name, c.ok, err)
		}
	}
}

// An agent is created as a bot or a team agent (no person kind) with its team; the inactivity window is 60–10080.
func TestCreateAgentRequestValidation(t *testing.T) {
	v := validator.NewValidator()
	team := uuid.NewString()
	cases := map[string]struct {
		input dto.CreateAgentRequest
		ok    bool
	}{
		"bot":             {dto.CreateAgentRequest{Kind: "bot", Name: "Bot", TeamID: team}, true},
		"team":            {dto.CreateAgentRequest{Kind: "team", Name: "Desk", TeamID: team, SessionInactivityMinutes: 60}, true},
		"person":          {dto.CreateAgentRequest{Kind: "person", Name: "Ann", TeamID: team}, false},
		"ai":              {dto.CreateAgentRequest{Kind: "ai", Name: "Bot", TeamID: team}, false},
		"no team":         {dto.CreateAgentRequest{Kind: "bot", Name: "Bot"}, false},
		"bad team":        {dto.CreateAgentRequest{Kind: "bot", Name: "Bot", TeamID: "sales"}, false},
		"window too low":  {dto.CreateAgentRequest{Kind: "bot", Name: "Bot", TeamID: team, SessionInactivityMinutes: 59}, false},
		"window too high": {dto.CreateAgentRequest{Kind: "bot", Name: "Bot", TeamID: team, SessionInactivityMinutes: 10081}, false},
	}
	for name, c := range cases {
		if err := v.Struct(c.input); (err == nil) != c.ok {
			t.Errorf("%s: valid=%v, err=%v", name, c.ok, err)
		}
	}
}

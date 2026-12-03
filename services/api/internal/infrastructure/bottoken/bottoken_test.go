package bottoken

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const secret = "bot-token-test-secret-at-least-32-bytes"

func TestMintAndVerify(t *testing.T) {
	if _, err := New("short"); err == nil {
		t.Fatal("a short secret must be refused")
	}
	s, err := New(secret)
	if err != nil {
		t.Fatal(err)
	}
	tenant, agent := uuid.NewString(), uuid.NewString()
	token, err := s.Mint(tenant, agent, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	caller, err := s.Verify(token)
	if err != nil || caller.TenantID != tenant || caller.AgentID != agent {
		t.Fatalf("verify: %+v %v", caller, err)
	}
	if _, err := s.Mint("x", agent, time.Minute); err == nil {
		t.Fatal("tenant must be a UUID")
	}

	other, _ := New(secret + "-other")
	if _, err := other.Verify(token); err == nil {
		t.Fatal("another secret must not verify")
	}
	if _, err := s.Verify(token + "x"); err == nil {
		t.Fatal("a tampered token must not verify")
	}
	expired := &Signer{secret: []byte(secret), now: func() time.Time { return time.Now().Add(-time.Hour) }}
	old, _ := expired.Mint(tenant, agent, time.Minute)
	if _, err := s.Verify(old); err == nil {
		t.Fatal("an expired token must not verify")
	}
	// A token signed with the right secret but another audience, algorithm or a long lifetime is refused.
	for name, c := range map[string]claims{
		"audience":  {Tenant: tenant, Agent: agent, RegisteredClaims: jwt.RegisteredClaims{Audience: jwt.ClaimStrings{"hexta-user"}, IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))}},
		"lifetime":  {Tenant: tenant, Agent: agent, RegisteredClaims: jwt.RegisteredClaims{Audience: jwt.ClaimStrings{audience}, IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}},
		"no expiry": {Tenant: tenant, Agent: agent, RegisteredClaims: jwt.RegisteredClaims{Audience: jwt.ClaimStrings{audience}, IssuedAt: jwt.NewNumericDate(time.Now())}},
		"tenant":    {Tenant: "x", Agent: agent, RegisteredClaims: jwt.RegisteredClaims{Audience: jwt.ClaimStrings{audience}, IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))}},
	} {
		raw, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte(secret))
		if _, err := s.Verify(raw); err == nil {
			t.Fatalf("%s: must not verify", name)
		}
	}
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, claims{Tenant: tenant, Agent: agent}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := s.Verify(none); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("alg none must not verify")
	}
}

// Package bottoken mints and verifies the short-lived tokens a bot runtime presents on the bot action endpoints
// (agent conversation migration P8a, owner decisions Q2/Q3: bots use the same action contract as people, with a
// credential scoped to one tenant and one bot agent). Tokens are HS256 JWTs signed with a secret of their own; they
// carry only identifiers and are never accepted as a user session.
package bottoken

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	audience = "hexta-bot-actions"
	// MaxTTL bounds a token's lifetime; the runtime mints a fresh one per action batch.
	MaxTTL = 5 * time.Minute
	// MinSecretBytes is the shortest accepted signing secret.
	MinSecretBytes = 32
)

// ErrInvalid is every verification failure; callers answer 401 without details.
var ErrInvalid = errors.New("invalid bot token")

// Caller is the verified identity of a bot token.
type Caller struct {
	TenantID, AgentID string
}

type claims struct {
	Tenant string `json:"tid"`
	Agent  string `json:"aid"`
	jwt.RegisteredClaims
}

// Signer mints and verifies bot tokens with one secret.
type Signer struct {
	secret []byte
	now    func() time.Time
}

// New returns a signer; the secret must be at least MinSecretBytes long.
func New(secret string) (*Signer, error) {
	if len(secret) < MinSecretBytes {
		return nil, fmt.Errorf("bot token secret must be at least %d bytes", MinSecretBytes)
	}
	return &Signer{secret: []byte(secret), now: time.Now}, nil
}

// Mint issues a token for one bot agent of one tenant, valid for ttl (at most MaxTTL).
func (s *Signer) Mint(tenant, agent string, ttl time.Duration) (string, error) {
	if _, err := uuid.Parse(tenant); err != nil {
		return "", fmt.Errorf("tenant must be a UUID")
	}
	if _, err := uuid.Parse(agent); err != nil {
		return "", fmt.Errorf("agent must be a UUID")
	}
	if ttl <= 0 || ttl > MaxTTL {
		ttl = MaxTTL
	}
	now := s.now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{Tenant: tenant, Agent: agent, RegisteredClaims: jwt.RegisteredClaims{
		Audience: jwt.ClaimStrings{audience}, Subject: "bot:" + agent, IssuedAt: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(ttl)), ID: uuid.NewString(),
	}})
	return token.SignedString(s.secret)
}

// Verify checks the signature, algorithm, audience and expiry (with a lifetime of at most MaxTTL) and returns the
// caller.
func (s *Signer) Verify(raw string) (Caller, error) {
	var c claims
	_, err := jwt.ParseWithClaims(raw, &c, func(t *jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithAudience(audience), jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(), jwt.WithTimeFunc(s.now))
	if err != nil || c.IssuedAt == nil || c.ExpiresAt.Sub(c.IssuedAt.Time) > MaxTTL {
		return Caller{}, ErrInvalid
	}
	if _, err := uuid.Parse(c.Tenant); err != nil {
		return Caller{}, ErrInvalid
	}
	if _, err := uuid.Parse(c.Agent); err != nil {
		return Caller{}, ErrInvalid
	}
	return Caller{TenantID: c.Tenant, AgentID: c.Agent}, nil
}

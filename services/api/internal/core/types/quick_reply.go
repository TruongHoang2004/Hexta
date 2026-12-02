package types

import (
	"strings"
	"time"
)

// Quick reply limits: lengths count characters (runes) after trimming.
const (
	QuickReplyMaxTitle     = 80
	QuickReplyMaxBody      = 2000
	QuickReplyMaxPerTenant = 200
)

// QuickReply is an owner-managed canned reply staff insert into a conversation. Version is the optimistic version.
type QuickReply struct {
	ID, TenantID, Title, Body string
	Version                   int64
	CreatedBy, UpdatedBy      string
	CreatedAt, UpdatedAt      time.Time
}

// QuickReplyInput is a create or update; ExpectedVersion is ignored on create.
type QuickReplyInput struct {
	Title, Body     string
	ExpectedVersion int64
}

// QuickReplyTitleKey is the case-insensitive identity of a title: titles are unique per tenant by this key and
// listed in its order. It is computed in Go so it does not depend on the database collation.
func QuickReplyTitleKey(title string) string {
	return strings.ToLower(title)
}

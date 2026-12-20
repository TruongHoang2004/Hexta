package repository

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
)

// conversationTables are the tables only the messaging command process writes. The messaging write boundary migration
// revokes the restricted API role's write privileges on exactly these; a new table that belongs here is added to both.
var conversationTables = []string{
	"messaging_threads", "messaging_turns", "messaging_messages", "messaging_message_attachments", "messaging_uploads",
	"messaging_ingress", "outbound_intents", "outbound_attempts",
}

func TestRestrictedRoleCannotWriteConversationTables(t *testing.T) {
	db := testutil.Database(t)
	app := testutil.AppRoleDatabase(t, db)

	boundary := map[string]bool{}
	for _, table := range conversationTables {
		boundary[table] = true
	}
	var tables []string
	if err := db.Raw(`SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE' ORDER BY 1`).Scan(&tables).Error; err != nil || len(tables) == 0 {
		t.Fatal("cannot list tables", err)
	}
	seen := map[string]bool{}
	for _, table := range tables {
		seen[table] = true
		for _, privilege := range []string{"INSERT", "UPDATE", "DELETE"} {
			var allowed bool
			if err := db.Raw(`SELECT has_table_privilege(?, ?, ?)`, testutil.AppRole, table, privilege).Scan(&allowed).Error; err != nil {
				t.Fatal(err)
			}
			if boundary[table] && allowed {
				t.Errorf("%s may %s %s, a conversation table", testutil.AppRole, privilege, table)
			}
			// Everything else stays writable: settings, outbox, read models, bot decisions and the rest.
			if !boundary[table] && !allowed && table != "atlas_schema_revisions" {
				t.Errorf("%s may not %s %s, which is not a conversation table", testutil.AppRole, privilege, table)
			}
		}
		var read bool
		if err := db.Raw(`SELECT has_table_privilege(?, ?, 'SELECT')`, testutil.AppRole, table).Scan(&read).Error; err != nil || (!read && table != "atlas_schema_revisions") {
			t.Errorf("%s must read %s", testutil.AppRole, table)
		}
	}
	var missing []string
	for table := range boundary {
		if !seen[table] {
			missing = append(missing, table)
		}
	}
	sort.Strings(missing)
	if len(missing) != 0 {
		t.Fatalf("conversation tables that do not exist: %v", missing)
	}

	// The privilege is enforced by PostgreSQL, not only declared: an actual write is refused.
	for _, statement := range []string{
		`INSERT INTO messaging_messages (id) VALUES (gen_random_uuid())`,
		`UPDATE messaging_turns SET version = version`,
		`DELETE FROM outbound_intents`,
		`UPDATE messaging_threads SET updated_at = updated_at`,
	} {
		// A constraint violation would also be an error, so the refusal must be the privilege check itself.
		if err := app.Exec(statement).Error; err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("the restricted role was not refused by privileges: %s (%v)", statement, err)
		}
	}
	if err := app.Exec(`INSERT INTO messaging_ingress_quarantine(identity, reason, received_at) VALUES ('x', 'test', now())`).Error; err != nil {
		t.Errorf("the ingress worker's quarantine ledger must stay writable: %v", err)
	}
	var count int64
	if err := app.Raw(`SELECT count(*) FROM messaging_messages`).Scan(&count).Error; err != nil {
		t.Errorf("the restricted role must read conversation tables: %v", err)
	}
}

// conversationWriters are the repository files that contain a write to a conversation table. Every one of them runs
// only in the messaging command process (its services are built there; see bootstrap.BuildMessagingWrite,
// BuildRunCallback and BuildTurnExpiry). A new file that writes a conversation table must be added here on purpose,
// and its caller must run in the messaging command process or be reached from it over the write boundary gRPC.
// EPIC-013 R4 split the messaging store's writes by concern (messaging_threads.go, messaging_sessions.go,
// messaging_ranges.go: all MessagingStore methods) and removed the inbox realignment from agent_settings_repository.go
// and the in-place session writes from messaging_session_repository.go, which no longer write a conversation table.
var conversationWriters = []string{
	"delivery_repository.go", "ingress_repository.go", "messaging_maintenance.go", "messaging_ranges.go", "messaging_repository.go",
	"messaging_sessions.go", "messaging_threads.go", "messaging_turn_expiry.go", "reply_repository.go",
}

var (
	// Raw SQL that writes a conversation table.
	conversationSQLWrite = regexp.MustCompile(`(?i)(INSERT\s+INTO|UPDATE|DELETE\s+FROM)\s+(` + strings.Join(conversationTables, "|") + `)\b`)
	// A GORM model of a conversation table used with a write call; the call may start on the next line after a dot.
	conversationModel = regexp.MustCompile(`messagingmodel\.(Thread|Turn|Message|Attachment|Upload|OutboundIntent|OutboundAttempt)\b`)
	gormWrite         = regexp.MustCompile(`\.\s*(Create|Update|Updates|UpdateColumn|UpdateColumns|Delete|Save)\(`)
)

// TestConversationTableWritesStayInTheWriterFiles fails when a repository file that is not a known conversation
// writer starts writing a conversation table, so a writer cannot appear in the public API, the ingress worker or the
// bot worker without a conscious decision. The restricted database role enforces the same boundary at runtime.
func TestConversationTableWritesStayInTheWriterFiles(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("cannot list repository files", err)
	}
	var found []string
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := string(source)
		if conversationSQLWrite.MatchString(text) || (conversationModel.MatchString(text) && gormWrite.MatchString(text)) {
			found = append(found, file)
		}
	}
	sort.Strings(found)
	want := append([]string(nil), conversationWriters...)
	sort.Strings(want)
	if strings.Join(found, ",") != strings.Join(want, ",") {
		t.Fatalf("conversation table writers changed:\n  found %v\n  known %v\nA new writer must run only in the messaging command process; update conversationWriters and the write boundary migration.", found, want)
	}
}

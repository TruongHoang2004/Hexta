// Command reply-baseline prints the reply-flow baseline (EPIC-009 P0) as JSON: inbound-to-decision latency,
// inbound-to-reply latency, router handoff rate, handoffs by needs_human_reason, automatic sends and proposal
// outcomes, for proposals created in one window. It only reads, inside one read-only snapshot transaction, and prints counts and
// durations: no message text, customer or staff identifiers.
//
// The database URL comes from API_DATABASE_URL in the trusted operator environment. See README.md next to this file.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var tenantID = regexp.MustCompile(`^[A-Za-z0-9-]{1,36}$`)

func main() {
	tenant := flag.String("tenant", "", "report one tenant (workspace ID); default every tenant")
	since := flag.Duration("since", 7*24*time.Hour, "window length ending at -to")
	toFlag := flag.String("to", "", "window end, RFC 3339 (default now)")
	out := flag.String("out", "", "write the JSON report to this file instead of stdout")
	flag.Parse()
	dsn := os.Getenv("API_DATABASE_URL")
	if dsn == "" {
		exit("provide API_DATABASE_URL through the trusted operator environment")
	}
	if *tenant != "" && !tenantID.MatchString(*tenant) {
		exit("invalid -tenant")
	}
	if *since <= 0 {
		exit("-since must be positive")
	}
	to := time.Now().UTC()
	if *toFlag != "" {
		parsed, err := time.Parse(time.RFC3339, *toFlag)
		if err != nil {
			exit("invalid -to; use RFC 3339, e.g. 2026-12-03T00:00:00Z")
		}
		to = parsed.UTC()
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		exit("cannot connect to the API database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	report, failure := repository.NewReplyBaselineRepository(db).ReplyBaseline(ctx, *tenant, to.Add(-*since), to)
	if failure != nil {
		exit("cannot read the reply baseline; verify the database and applied migrations")
	}
	body, err := json.MarshalIndent(struct {
		Kind        string    `json:"kind"`
		GeneratedAt time.Time `json:"generated_at"`
		types.ReplyBaseline
	}{"hexta.reply_baseline.v1", time.Now().UTC(), report}, "", "  ")
	if err != nil {
		exit("cannot encode the report")
	}
	body = append(body, '\n')
	if *out == "" {
		_, _ = os.Stdout.Write(body)
		return
	}
	if err := os.WriteFile(*out, body, 0o600); err != nil {
		exit("cannot write -out")
	}
}

func exit(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}

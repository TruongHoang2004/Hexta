// Command thread-state-check reports, as JSON, whether the conversation threads, sessions and messages keep the
// invariants of the thread, agent and session model (EPIC-013 R4): the thread state against its open session, session
// ranges, one engaged thread per customer, the per-thread message numbering and the waiting fields. It only reads,
// inside one read-only snapshot transaction, and prints counts plus at most -samples IDs per check: no message text,
// external key, customer or staff identifier. It exits 2 when any check has a finding.
//
// The database URL comes from API_DATABASE_URL in the trusted operator environment. See README.md next to this file.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var tenantID = regexp.MustCompile(`^[A-Za-z0-9-]{1,36}$`)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv("API_DATABASE_URL"), os.Stdout, os.Stderr))
}

// run is the command without the process: it parses args, checks the database at dsn and returns the exit code (0 no
// finding, 2 findings, 1 usage or operational error). Messages never include the URL or a driver error.
func run(args []string, dsn string, stdout, stderr io.Writer) int {
	fail := func(message string) int {
		fmt.Fprintln(stderr, message)
		return 1
	}
	flags := flag.NewFlagSet("thread-state-check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	tenant := flags.String("tenant", "", "check one tenant (workspace ID); default every tenant")
	samples := flags.Int("samples", 20, "list at most this many offending IDs per check (0-500)")
	out := flags.String("out", "", "write the JSON report to this file instead of stdout")
	if err := flags.Parse(args); err != nil {
		return 1
	}
	if flags.NArg() > 0 {
		return fail("unexpected arguments")
	}
	if dsn == "" {
		return fail("provide API_DATABASE_URL through the trusted operator environment")
	}
	if *tenant != "" && !tenantID.MatchString(*tenant) {
		return fail("invalid -tenant")
	}
	if *samples < 0 || *samples > 500 {
		return fail("-samples must be between 0 and 500")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return fail("cannot connect to the API database")
	}
	if sqlDB, err := db.DB(); err == nil {
		defer sqlDB.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	report, failure := repository.NewThreadStateRepository(db).ThreadStateCheck(ctx, *tenant, *samples)
	if failure != nil {
		return fail("cannot check the thread state; verify the database and applied migrations")
	}
	body, err := json.MarshalIndent(struct {
		Kind        string    `json:"kind"`
		GeneratedAt time.Time `json:"generated_at"`
		repository.ThreadStateReport
	}{"hexta.thread_state_check.v1", time.Now().UTC(), report}, "", "  ")
	if err != nil {
		return fail("cannot encode the report")
	}
	body = append(body, '\n')
	if *out == "" {
		_, _ = stdout.Write(body)
	} else if err := os.WriteFile(*out, body, 0o600); err != nil {
		return fail("cannot write -out")
	}
	if report.Findings > 0 {
		return 2
	}
	return 0
}

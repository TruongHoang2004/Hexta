// Command turn-assignment-check reports, as JSON, whether every turn's agent-model assignment (assignee_agent_id,
// team_id, inbox_id) agrees with the assignment derived from its legacy control fields (EPIC-009 P3 dual write). It
// only reads, inside one read-only snapshot transaction, and prints counts plus at most -samples turn IDs: no message
// text, customer or staff identifiers. It exits 2 when any turn is mismatched or unresolved.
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
	tenant := flag.String("tenant", "", "check one tenant (workspace ID); default every tenant")
	samples := flag.Int("samples", 20, "list at most this many mismatched or unresolved turn IDs (0-500)")
	out := flag.String("out", "", "write the JSON report to this file instead of stdout")
	flag.Parse()
	dsn := os.Getenv("API_DATABASE_URL")
	if dsn == "" {
		exit("provide API_DATABASE_URL through the trusted operator environment")
	}
	if *tenant != "" && !tenantID.MatchString(*tenant) {
		exit("invalid -tenant")
	}
	if *samples < 0 || *samples > 500 {
		exit("-samples must be between 0 and 500")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		exit("cannot connect to the API database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	report, failure := repository.NewTurnAssignmentRepository(db).TurnAssignmentCheck(ctx, *tenant, *samples)
	if failure != nil {
		exit("cannot check turn assignments; verify the database and applied migrations")
	}
	body, err := json.MarshalIndent(struct {
		Kind        string    `json:"kind"`
		GeneratedAt time.Time `json:"generated_at"`
		types.TurnAssignmentReport
	}{"hexta.turn_assignment_check.v1", time.Now().UTC(), report}, "", "  ")
	if err != nil {
		exit("cannot encode the report")
	}
	body = append(body, '\n')
	if *out == "" {
		_, _ = os.Stdout.Write(body)
	} else if err := os.WriteFile(*out, body, 0o600); err != nil {
		exit("cannot write -out")
	}
	if report.Mismatched > 0 || report.Unresolved > 0 {
		os.Exit(2)
	}
}

func exit(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}

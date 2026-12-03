// Command bot-runtime is the operator tool of the bot runtime cutover (agent conversation migration P8c/P8d):
//
//	bot-runtime report [-tenant ID] [-since 24h] [-samples 20]  shadow decisions vs the reply router, as JSON
//	bot-runtime switch -tenant ID -runtime v1|v2                 move one tenant to the bot worker (v2) or back (v1)
//
// The database URL comes from API_DATABASE_URL in the trusted operator environment. The report prints counts, route
// classes and IDs only. Switch order (plan P8): the demo tenant, internal tenants, then all; v1 is the rollback.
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
	if len(os.Args) < 2 {
		exit("usage: bot-runtime report|switch [flags]")
	}
	dsn := os.Getenv("API_DATABASE_URL")
	if dsn == "" {
		exit("provide API_DATABASE_URL through the trusted operator environment")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		exit("cannot connect to the API database")
	}
	repo := repository.NewBotShadowRepository(db)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	switch os.Args[1] {
	case "report":
		flags := flag.NewFlagSet("report", flag.ExitOnError)
		tenant := flags.String("tenant", "", "one tenant (workspace ID); default every tenant")
		since := flags.Duration("since", 7*24*time.Hour, "compare decisions of this period")
		samples := flags.Int("samples", 20, "list at most this many mismatches (0-500)")
		_ = flags.Parse(os.Args[2:])
		if *tenant != "" && !tenantID.MatchString(*tenant) {
			exit("invalid -tenant")
		}
		if *samples < 0 || *samples > 500 || *since <= 0 {
			exit("invalid -samples or -since")
		}
		report, failure := repo.BotShadowReport(ctx, *tenant, time.Now().UTC().Add(-*since), *samples)
		if failure != nil {
			exit("cannot build the shadow report; verify the database and applied migrations")
		}
		body, _ := json.MarshalIndent(struct {
			Kind        string    `json:"kind"`
			GeneratedAt time.Time `json:"generated_at"`
			types.BotShadowReport
		}{"hexta.bot_shadow_report.v1", time.Now().UTC(), report}, "", "  ")
		_, _ = os.Stdout.Write(append(body, '\n'))
	case "switch":
		flags := flag.NewFlagSet("switch", flag.ExitOnError)
		tenant := flags.String("tenant", "", "tenant (workspace ID)")
		runtime := flags.String("runtime", "", "v1 (reply router) or v2 (bot worker)")
		_ = flags.Parse(os.Args[2:])
		if !tenantID.MatchString(*tenant) {
			exit("-tenant required")
		}
		previous, failure := repo.SetBotRuntime(ctx, *tenant, *runtime)
		if failure != nil {
			exit("cannot switch: " + failure.GetDetail())
		}
		fmt.Printf("tenant %s: bot runtime %s -> %s\n", *tenant, previous, *runtime)
	default:
		exit("usage: bot-runtime report|switch [flags]")
	}
}

func exit(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}

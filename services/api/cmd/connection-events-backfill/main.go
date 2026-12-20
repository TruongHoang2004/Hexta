// Command connection-events-backfill queues one connection.changed event per existing connection (or one tenant's
// connections) in core_outbox. Run it after the hexta.connections.events.v1 topic exists and before the conversation
// context relies on the feed, so its connection projection starts complete. It is safe to run again: the events are
// snapshots with an unchanged version. The database URL comes from API_DATABASE_URL; nothing is printed except the count.
package main

import (
	"context"
	"flag"
	"fmt"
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
	tenant := flag.String("tenant", "", "backfill one tenant (workspace ID)")
	all := flag.Bool("all-tenants", false, "backfill every tenant")
	flag.Parse()
	dsn := os.Getenv("API_DATABASE_URL")
	if dsn == "" {
		exit("provide API_DATABASE_URL through the trusted operator environment")
	}
	if *all == (*tenant != "") {
		exit("choose exactly one of -tenant <id> or -all-tenants")
	}
	if *tenant != "" && !tenantID.MatchString(*tenant) {
		exit("invalid -tenant")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		exit("cannot connect to the API database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	count, failure := repository.NewChannelRepository(db).EmitAllConnectionEvents(ctx, *tenant)
	if failure != nil {
		exit("backfill failed; verify the database and applied migrations")
	}
	fmt.Printf("Queued %d connection.changed events.\n", count)
}

func exit(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}

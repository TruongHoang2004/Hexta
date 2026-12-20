// Package testutil provisions disposable PostgreSQL databases using real Atlas history.
package testutil

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Database never migrates an existing application database. The configured URL
// is used only to create/drop a randomly named test database on an explicit server.
func Database(t *testing.T) *gorm.DB {
	t.Helper()
	db, _ := database(t, "")
	return db
}

// DatabaseBefore returns a disposable database migrated with the API history up to, but not including, the
// migration of the given version, and a function that applies the rest of the history. It lets a test seed rows
// that a data migration must transform, using the real Atlas history on both steps.
func DatabaseBefore(t *testing.T, version string) (*gorm.DB, func()) {
	t.Helper()
	return database(t, version)
}

// DatabaseSteps returns a disposable database migrated with the API history up to, but not including, the migration
// of version before, and a function that applies the history further: up to, but not including, the migration of
// version until, or the whole rest when until is "". It lets a test observe what a data migration did before a later
// migration of the history changes the same rows again (the EPIC-013 R4 conversation reset deletes every conversation
// row an older backfill wrote). The versions passed to successive calls must increase.
func DatabaseSteps(t *testing.T, before string) (*gorm.DB, func(until string)) {
	t.Helper()
	db, apply := database(t, before)
	dir := apiHistoryDir()
	applied := historyBefore(t, dir, before)
	return db, func(until string) {
		t.Helper()
		if until == "" {
			apply()
			return
		}
		target := historyBefore(t, dir, until)
		if target <= applied {
			t.Fatalf("API migration %s is not after the migrations already applied", until)
		}
		applyAmount(t, db, dir, strconv.Itoa(target-applied))
		applied = target
	}
}

// apiHistoryDir is the API migration history of the repository.
func apiHistoryDir() string {
	_, source, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(source), "../../../../migrations/api"))
}

// historyBefore counts the API migrations that precede the migration of the given version, which must exist.
func historyBefore(t *testing.T, dir, version string) int {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil {
		t.Fatal("cannot list the API migration history")
	}
	count, found := 0, false
	for _, file := range files {
		name := filepath.Base(file)
		if strings.HasPrefix(name, version+"_") {
			found = true
		} else if name < version {
			count++
		}
	}
	if !found || count == 0 {
		t.Fatalf("API migration %s is not in the history", version)
	}
	return count
}

// DatabaseURL returns the connection URL of the disposable database db is connected to (from Database,
// DatabaseBefore or DatabaseSteps), for code under test that opens its own connection, such as an operator command.
// It carries the test server's credentials: never print or log it.
func DatabaseURL(t *testing.T, db *gorm.DB) string {
	t.Helper()
	dsn := os.Getenv("API_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("SALES_TEST_DATABASE_URL")
	}
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("test database URL must be a PostgreSQL URL")
	}
	var name string
	if err := db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || !strings.HasPrefix(name, "hexta_test_") {
		t.Fatal("cannot read the disposable database name")
	}
	parsed.Path = "/" + name
	query := parsed.Query()
	query.Set("search_path", "public")
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

// applyAmount applies the next amount migrations of the API history to the disposable database db is connected to.
func applyAmount(t *testing.T, db *gorm.DB, dir, amount string) {
	t.Helper()
	target := DatabaseURL(t, db)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	// Do not print migration command arguments, database URLs or driver errors.
	if err := exec.CommandContext(ctx, "atlas", "migrate", "apply", "--dir", "file://"+dir, "--url", target,
		"--revisions-schema", "atlas_schema_revisions", amount).Run(); err != nil {
		t.Fatal("Atlas failed to apply the API history to the disposable test database")
	}
}

func database(t *testing.T, before string) (*gorm.DB, func()) {
	t.Helper()
	dsn := os.Getenv("API_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("SALES_TEST_DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("API_TEST_DATABASE_URL is required for Atlas/PostgreSQL database tests")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") {
		t.Fatal("test database URL must be a PostgreSQL URL")
	}
	if _, err := exec.LookPath("atlas"); err != nil {
		t.Fatal("Atlas CLI is required for configured PostgreSQL tests")
	}
	_, source, _, _ := runtime.Caller(0)
	dir := filepath.Clean(filepath.Join(filepath.Dir(source), "../../../../migrations/api"))
	amount := ""
	if before != "" {
		files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
		if err != nil {
			t.Fatal("cannot list the API migration history")
		}
		count, found := 0, false
		for _, file := range files {
			name := filepath.Base(file)
			if strings.HasPrefix(name, before+"_") {
				found = true
			} else if name < before {
				count++
			}
		}
		if !found || count == 0 {
			t.Fatalf("API migration %s is not in the history", before)
		}
		amount = strconv.Itoa(count)
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("cannot connect to the explicit test PostgreSQL server")
	}
	adminSQL, _ := admin.DB()
	t.Cleanup(func() { _ = adminSQL.Close() })
	name := "hexta_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	// A full history is copied from a template migrated once per history (CI speed plan): applying the whole Atlas
	// history for every test dominated the suite. A partial history (DatabaseBefore) still applies it directly.
	template := ""
	if before == "" {
		template, err = migratedTemplate(admin, *parsed, dir)
		if err != nil {
			t.Fatal(err.Error())
		}
	}
	if err := createDatabase(admin, name, template); err != nil {
		t.Fatal("cannot create disposable Atlas test database")
	}
	t.Cleanup(func() {
		if err := admin.Exec(`DROP DATABASE IF EXISTS "` + name + `" WITH (FORCE)`).Error; err != nil {
			t.Error("could not drop disposable Atlas test database")
		}
	})
	parsed.Path = "/" + name
	query := parsed.Query()
	query.Set("search_path", "public")
	parsed.RawQuery = query.Encode()
	apply := func(amount string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		args := []string{"migrate", "apply", "--dir", "file://" + dir, "--url", parsed.String(), "--revisions-schema", "atlas_schema_revisions"}
		if amount != "" {
			args = append(args, amount)
		}
		// Do not print migration command arguments, database URLs or driver errors.
		if err := exec.CommandContext(ctx, "atlas", args...).Run(); err != nil {
			t.Fatal("Atlas failed to apply the API history to the disposable test database")
		}
	}
	if template == "" {
		apply(amount)
	}
	db, err := gorm.Open(postgres.Open(parsed.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("cannot connect to the migrated disposable test database")
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db, func() { apply("") }
}

var templates sync.Map // template name -> *templateOnce

type templateOnce struct {
	once sync.Once
	err  error
}

// migratedTemplate returns a template database holding the full API history, named after the history's atlas.sum, so
// a changed history gets a new template. Test processes running in parallel share it: the first one creates it under
// an advisory lock and marks it a template only once migrated; a template left unmarked by a crash is rebuilt.
func migratedTemplate(admin *gorm.DB, server url.URL, dir string) (string, error) {
	sum, err := os.ReadFile(filepath.Join(dir, "atlas.sum"))
	if err != nil {
		return "", errors.New("cannot read the API migration history checksum")
	}
	digest := sha256.Sum256(sum)
	name := "hexta_tpl_" + hex.EncodeToString(digest[:8])
	value, _ := templates.LoadOrStore(name, &templateOnce{})
	entry := value.(*templateOnce)
	entry.once.Do(func() { entry.err = buildTemplate(admin, server, dir, name) })
	return name, entry.err
}

func buildTemplate(admin *gorm.DB, server url.URL, dir, name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	sqlDB, err := admin.DB()
	if err != nil {
		return errors.New("cannot open the test PostgreSQL server")
	}
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return errors.New("cannot connect to the test PostgreSQL server")
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(hashtext($1))`, name); err != nil {
		return errors.New("cannot lock the test template database")
	}
	defer func() { _, _ = conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock(hashtext($1))`, name) }()
	var ready *bool
	if err := conn.QueryRowContext(ctx, `SELECT datistemplate FROM pg_database WHERE datname = $1`, name).Scan(&ready); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return errors.New("cannot read the test template database")
	}
	if ready != nil && *ready {
		return nil
	}
	if ready != nil {
		if _, err := conn.ExecContext(ctx, `DROP DATABASE "`+name+`" WITH (FORCE)`); err != nil {
			return errors.New("cannot drop an incomplete test template database")
		}
	}
	if _, err := conn.ExecContext(ctx, `CREATE DATABASE "`+name+`"`); err != nil {
		return errors.New("cannot create the test template database")
	}
	server.Path = "/" + name
	query := server.Query()
	query.Set("search_path", "public")
	server.RawQuery = query.Encode()
	// Do not print migration command arguments, database URLs or driver errors.
	if err := exec.CommandContext(ctx, "atlas", "migrate", "apply", "--dir", "file://"+dir, "--url", server.String(),
		"--revisions-schema", "atlas_schema_revisions").Run(); err != nil {
		return errors.New("Atlas failed to apply the API history to the test template database")
	}
	if _, err := conn.ExecContext(ctx, `ALTER DATABASE "`+name+`" WITH IS_TEMPLATE true`); err != nil {
		return errors.New("cannot mark the test template database")
	}
	return nil
}

// createDatabase creates an empty database, or a copy of template. A copy fails while another session is connected
// to the template (briefly, e.g. a parallel process checking it), so it is retried.
func createDatabase(admin *gorm.DB, name, template string) error {
	statement := `CREATE DATABASE "` + name + `"`
	if template != "" {
		statement += ` TEMPLATE "` + template + `"`
	}
	var err error
	for attempt := 0; attempt < 20; attempt++ {
		if err = admin.Exec(statement).Error; err == nil || template == "" || !strings.Contains(err.Error(), "being accessed by other users") {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
}

// AppRole is the restricted login role of the API-family processes other than messaging-command. Its grants come from
// the messaging write boundary migration, which applies them only where the role already exists.
const AppRole = "hexta_api_app"

// AppRoleDatabase connects to the same disposable database as db as the restricted API login role, so a test can run
// code the way the public API, the ingress worker or the bot worker run it in production: with read access to the
// conversation tables and no write access. It skips unless API_TEST_APP_ROLE_PASSWORD names the password of a role
// created in the test server before the disposable database was migrated.
func AppRoleDatabase(t *testing.T, db *gorm.DB) *gorm.DB {
	t.Helper()
	password := os.Getenv("API_TEST_APP_ROLE_PASSWORD")
	if password == "" {
		t.Skip("API_TEST_APP_ROLE_PASSWORD is required for restricted-role database tests")
	}
	dsn := os.Getenv("API_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("SALES_TEST_DATABASE_URL")
	}
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("test database URL must be a PostgreSQL URL")
	}
	var name string
	if err := db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || name == "" {
		t.Fatal("cannot read the disposable database name")
	}
	parsed.User = url.UserPassword(AppRole, password)
	parsed.Path = "/" + name
	query := parsed.Query()
	query.Set("search_path", "public")
	parsed.RawQuery = query.Encode()
	app, err := gorm.Open(postgres.Open(parsed.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("cannot connect as the restricted API role; create it before the disposable database is migrated")
	}
	sqlDB, _ := app.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	return app
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type checkReport struct {
	Kind        string    `json:"kind"`
	GeneratedAt time.Time `json:"generated_at"`
	repository.ThreadStateReport
}

func TestUsageErrorsExitOne(t *testing.T) {
	for name, c := range map[string]struct {
		args []string
		dsn  string
		want string
	}{
		"no database":      {nil, "", "API_DATABASE_URL"},
		"bad tenant":       {[]string{"-tenant", "a;b"}, "postgres://localhost/x", "invalid -tenant"},
		"too many samples": {[]string{"-samples", "501"}, "postgres://localhost/x", "-samples"},
		"negative samples": {[]string{"-samples", "-1"}, "postgres://localhost/x", "-samples"},
		"unknown flag":     {[]string{"-fix"}, "postgres://localhost/x", "flag provided but not defined"},
		"stray argument":   {[]string{"now"}, "postgres://localhost/x", "unexpected arguments"},
		"unreachable":      {nil, "postgres://hexta:secret@127.0.0.1:1/x?connect_timeout=1", "cannot connect"},
	} {
		var stdout, stderr bytes.Buffer
		require.Equal(t, 1, run(c.args, c.dsn, &stdout, &stderr), name)
		require.Contains(t, stderr.String(), c.want, name)
		require.NotContains(t, stderr.String(), "secret", name)
		require.Empty(t, stdout.String(), name)
	}
}

// A consistent database exits 0 with the report on stdout; a broken invariant exits 2 and the report, written to -out
// with mode 0600, names the thread by ID only.
func TestReportAndExitCode(t *testing.T) {
	ctx := context.Background()
	db := testutil.Database(t)
	dsn := testutil.DatabaseURL(t, db)
	tenant := uuid.NewString()
	_, appErr := repository.NewTenantDBRepository(db).CreateTenant(ctx, &model.Tenant{ID: tenant, Name: "Shop", Slug: "shop-" + tenant, Plan: model.PlanFree,
		Status: model.TenantStatusActive, OwnerID: "owner"}, "owner")
	require.Nil(t, appErr)
	thread := uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO messaging_threads (id, tenant_id, external_key, display_name, created_at, updated_at, agent_id)
		SELECT ?, ?, 'sim:customer-secret', 'Customer Name', now(), now(), id FROM agents WHERE tenant_id = ? AND is_default`, thread, tenant, tenant).Error)

	var stdout, stderr bytes.Buffer
	require.Equal(t, 0, run([]string{"-tenant", tenant}, dsn, &stdout, &stderr), stderr.String())
	var report checkReport
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &report))
	require.Equal(t, "hexta.thread_state_check.v1", report.Kind)
	require.Equal(t, tenant, report.Tenant)
	require.EqualValues(t, 1, report.Threads)
	require.Zero(t, report.Findings)
	require.Len(t, report.Checks, len(repository.ThreadStateChecks))

	// A bot state without a bot session.
	require.NoError(t, db.Exec(`UPDATE messaging_threads SET state = 'bot' WHERE id = ?`, thread).Error)
	out := filepath.Join(t.TempDir(), "check.json")
	stdout.Reset()
	require.Equal(t, 2, run([]string{"-samples", "5", "-out", out}, dsn, &stdout, &stderr), stderr.String())
	require.Empty(t, stdout.String(), "the report goes to -out")
	info, err := os.Stat(out)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	body, err := os.ReadFile(out)
	require.NoError(t, err)
	report = checkReport{}
	require.NoError(t, json.Unmarshal(body, &report))
	require.EqualValues(t, 1, report.Findings)
	require.Equal(t, []repository.ThreadStateSample{{TenantID: tenant, ThreadID: thread}}, report.Checks[repository.ThreadStateCheckSession].Samples)
	for _, private := range []string{"customer-secret", "Customer Name", "owner"} {
		require.False(t, strings.Contains(string(body), private), "the report leaks %q", private)
	}
}

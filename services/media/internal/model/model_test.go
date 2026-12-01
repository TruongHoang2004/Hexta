package model

import (
	"strings"
	"testing"
	"time"
)

func TestLimits(t *testing.T) {
	if KindImage.MaxBytes() != 10<<20 || KindAvatar.MaxBytes() != 10<<20 || KindVideo.MaxBytes() != 100<<20 || KindFile.MaxBytes() != 100<<20 {
		t.Fatal("size limits")
	}
	if Kind("audio").Valid() || !KindFile.Valid() {
		t.Fatal("kinds")
	}
}

func TestKeysAreScopedByTenantAndObject(t *testing.T) {
	created := time.Date(2026, 3, 9, 23, 0, 0, 0, time.FixedZone("ICT", 7*3600))
	if got := Key("t1", "o1", created, VariantThumb, "jpg"); got != "t/t1/2026/03/o1/thumb.jpg" {
		t.Fatal(got)
	}
	if got := UploadKey("t1", "o1", created); got != "t/t1/2026/03/o1/original.upload" || !strings.HasPrefix(got, Prefix("t1", "o1", created)) {
		t.Fatal(got)
	}
	for _, bad := range []string{"", "../x", "a/b", "a b", strings.Repeat("a", 37)} {
		if ValidTenantID(bad) {
			t.Fatal("tenant id accepted", bad)
		}
	}
	if !ValidTenantID("0b9e4c56-8f8e-4a1e-9b38-2d1f8a7c6e10") {
		t.Fatal("uuid tenant rejected")
	}
}

func TestRetentionSelection(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	exp := ExpiresAt(KindImage, now.Add(-180*24*time.Hour), 180)
	if exp == nil || !exp.Equal(now) || ExpiresAt(KindAvatar, now, 180) != nil {
		t.Fatal("expires_at")
	}
	c := SweepCutoffs(now)
	future := now.Add(time.Hour)
	recent := now.Add(-time.Hour)
	cases := []struct {
		name            string
		status          Status
		created, update time.Time
		expires         *time.Time
		due             bool
	}{
		{"expired ready", StatusReady, recent, recent, exp, true},
		{"live ready", StatusReady, recent, recent, &future, false},
		{"avatar never expires", StatusReady, now.Add(-1000 * 24 * time.Hour), recent, nil, false},
		{"pending over 24h", StatusPending, now.Add(-25 * time.Hour), recent, &future, true},
		{"pending under 24h", StatusPending, now.Add(-23 * time.Hour), recent, &future, false},
		{"failed over 7d", StatusFailed, recent, now.Add(-8 * 24 * time.Hour), &future, true},
		{"failed under 7d", StatusFailed, recent, now.Add(-6 * 24 * time.Hour), &future, false},
		{"already deleted", StatusDeleted, recent, recent, exp, false},
	}
	for _, tc := range cases {
		if got := c.Due(tc.status, tc.created, tc.update, tc.expires); got != tc.due {
			t.Errorf("%s: due=%v", tc.name, got)
		}
	}
}

func TestSanitizeFilename(t *testing.T) {
	cases := map[string]string{
		"report.pdf":               "report.pdf",
		"../../etc/passwd":         "passwd",
		`C:\Users\a\hóa đơn.xlsx`:  "hóa đơn.xlsx",
		"bad\x00\r\n\"name\".txt":  "badname.txt",
		"evil\u202egpj.exe":        "evilgpj.exe",
		"...":                      "",
		"  spaced.txt  ":           "spaced.txt",
		"\xff\xfeinvalid-utf8.bin": "invalid-utf8.bin",
	}
	for in, want := range cases {
		if got := SanitizeFilename(in); got != want {
			t.Errorf("SanitizeFilename(%q) = %q, want %q", in, got, want)
		}
	}
	long := SanitizeFilename(strings.Repeat("ă", 300))
	if len(long) > 255 || !strings.HasPrefix(long, "ă") || strings.ToValidUTF8(long, "") != long {
		t.Fatal("long names are cut on a rune boundary", len(long))
	}
}

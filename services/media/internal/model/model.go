// Package model holds the media service's domain types and pure rules (limits, object keys, retention, filenames).
package model

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Kind string

const (
	KindAvatar Kind = "avatar"
	KindImage  Kind = "image"
	KindVideo  Kind = "video"
	KindFile   Kind = "file"
)

func (k Kind) Valid() bool {
	return k == KindAvatar || k == KindImage || k == KindVideo || k == KindFile
}

// MaxBytes is the owner-decided size limit (2026-12-01): images 10 MB, videos and other files 100 MB. Avatars are
// images. The same limits are CHECK constraints in migrations/schema/media.sql.
func (k Kind) MaxBytes() int64 {
	if k == KindVideo || k == KindFile {
		return 100 << 20
	}
	return 10 << 20
}

// IsImage reports whether the kind goes through the image pipeline (re-encode, resized variants).
func (k Kind) IsImage() bool { return k == KindAvatar || k == KindImage }

type Status string

const (
	StatusPending    Status = "pending"
	StatusProcessing Status = "processing"
	StatusReady      Status = "ready"
	StatusFailed     Status = "failed"
	StatusDeleted    Status = "deleted"
)

const (
	SourceRemote = "remote"
	SourceUpload = "upload"
)

// Variant names (media.variants.name).
const (
	VariantFull     = "full"
	VariantThumb    = "thumb"
	VariantSmall    = "small"
	VariantPoster   = "poster"
	VariantOriginal = "original"
)

// ValidVariant reports whether name is a known variant name.
func ValidVariant(name string) bool {
	switch name {
	case VariantFull, VariantThumb, VariantSmall, VariantPoster, VariantOriginal:
		return true
	}
	return false
}

// MaxAttempts bounds processing attempts; the object becomes failed afterwards.
const MaxAttempts = 6

type Object struct {
	ID             string
	TenantID       string
	Kind           Kind
	Source         string
	Status         Status
	IdempotencyKey string
	ContentType    string
	SizeBytes      int64
	SHA256         string
	Width          int
	Height         int
	DurationMS     int
	Filename       string
	ErrorCode      string
	CreatedAt      time.Time
	ReadyAt        *time.Time
	ExpiresAt      *time.Time
	DeletedAt      *time.Time
	Variants       []Variant
}

type Variant struct {
	Name        string
	Key         string
	ContentType string
	SizeBytes   int64
	Width       int
	Height      int
}

// ValidTenantID accepts the API's tenant identifiers (UUID strings) and nothing that could change an object key.
func ValidTenantID(s string) bool {
	if s == "" || len(s) > 36 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// Prefix is the R2 key prefix holding every key of one object: t/<tenant>/<yyyy>/<mm>/<object id>/.
func Prefix(tenantID, objectID string, created time.Time) string {
	return "t/" + tenantID + "/" + created.UTC().Format("2006/01") + "/" + objectID + "/"
}

// Key is the R2 key of one variant: t/<tenant>/<yyyy>/<mm>/<object id>/<name>.<ext>.
func Key(tenantID, objectID string, created time.Time, name, ext string) string {
	return Prefix(tenantID, objectID, created) + name + "." + ext
}

// UploadKey is where a browser PUTs an upload before CompleteUpload; the worker deletes it after processing.
func UploadKey(tenantID, objectID string, created time.Time) string {
	return Key(tenantID, objectID, created, VariantOriginal, "upload")
}

// ExpiresAt is when retention deletes an object: created + retention days. Avatars have no expiry; only the latest
// avatar per contact is kept, and the API deletes replaced ones.
func ExpiresAt(kind Kind, created time.Time, retentionDays int) *time.Time {
	if kind == KindAvatar {
		return nil
	}
	t := created.Add(time.Duration(retentionDays) * 24 * time.Hour)
	return &t
}

// Cutoffs selects objects for the retention sweep: expired objects, uploads or remote jobs still pending after 24h
// and failed objects after 7 days.
type Cutoffs struct {
	Expired      time.Time
	StalePending time.Time
	StaleFailed  time.Time
}

func SweepCutoffs(now time.Time) Cutoffs {
	return Cutoffs{Expired: now, StalePending: now.Add(-24 * time.Hour), StaleFailed: now.Add(-7 * 24 * time.Hour)}
}

// Due reports whether the sweep deletes an unpinned object; it mirrors repository.Store.Sweep, which never expires a
// pinned one.
func (c Cutoffs) Due(status Status, created, updated time.Time, expires *time.Time) bool {
	if status == StatusDeleted {
		return false
	}
	return (expires != nil && !expires.After(c.Expired)) ||
		(status == StatusPending && created.Before(c.StalePending)) ||
		(status == StatusFailed && updated.Before(c.StaleFailed))
}

// SanitizeFilename keeps a display name for a file: the base name, without control or path characters, at most 255
// bytes of valid UTF-8. It returns "" when nothing usable remains.
func SanitizeFilename(name string) string {
	name = strings.ToValidUTF8(name, "")
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case unicode.IsControl(r), r == '"', r == '<', r == '>', r == ':', r == '|', r == '?', r == '*', unicode.Is(unicode.Bidi_Control, r):
			continue
		}
		b.WriteRune(r)
	}
	name = strings.TrimSpace(b.String())
	name = strings.Trim(name, ".")
	for len(name) > 255 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

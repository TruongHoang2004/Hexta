package sniff

import "testing"

func TestDetectUsesMagicBytes(t *testing.T) {
	cases := map[string]string{
		"\xFF\xD8\xFF\xE0rest":                               JPEG,
		"\x89PNG\r\n\x1a\nrest":                              PNG,
		"GIF89a....":                                         GIF,
		"RIFF\x00\x00\x00\x00WEBPVP8 ":                       WebP,
		"\x00\x00\x00\x18ftypmp42\x00\x00":                   MP4,
		"\x00\x00\x00\x14ftypqt  \x00\x00":                   QuickTime,
		"\x00\x00\x00\x18ftypheic\x00\x00":                   "",
		"\x1A\x45\xDF\xA3\x9fB\x86\x81\x01B\x82\x84webm":     WebM,
		"\x1A\x45\xDF\xA3\x9fB\x86\x81\x01B\x82\x88matroska": Matroska,
		"%PDF-1.7":       PDF,
		"PK\x03\x04":     Zip,
		"<html><script>": "",
		"":               "",
	}
	for head, want := range cases {
		if got := Detect([]byte(head)); got != want {
			t.Errorf("Detect(%q) = %q, want %q", head, got, want)
		}
	}
}

func TestFileFallsBackToContentSniffing(t *testing.T) {
	if got := File([]byte("plain text body")); got != "text/plain" {
		t.Fatal(got)
	}
	if got := File([]byte{0, 1, 2, 3, 0xfe}); got != Octet {
		t.Fatal(got)
	}
	if got := File([]byte("%PDF-1.4")); got != PDF {
		t.Fatal(got)
	}
	// A declared ".jpg" means nothing: HTML stays HTML and is served only as an attachment.
	if got := File([]byte("<!DOCTYPE html><html>")); got != "text/html" {
		t.Fatal(got)
	}
}

func TestClassesAndExtensions(t *testing.T) {
	for _, ct := range []string{JPEG, PNG, GIF, WebP} {
		if !IsImage(ct) || IsVideo(ct) {
			t.Fatal(ct)
		}
	}
	for _, ct := range []string{MP4, QuickTime, WebM, Matroska} {
		if !IsVideo(ct) || IsImage(ct) {
			t.Fatal(ct)
		}
	}
	if Ext(JPEG) != "jpg" || Ext(QuickTime) != "mov" || Ext("text/plain") != "bin" {
		t.Fatal("extensions")
	}
}

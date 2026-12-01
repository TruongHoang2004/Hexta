// Package sniff decides a media type from magic bytes, never from a file extension or a declared type.
package sniff

import (
	"bytes"
	"mime"
	"net/http"
)

// HeadSize is how many leading bytes Detect needs.
const HeadSize = 512

const (
	JPEG      = "image/jpeg"
	PNG       = "image/png"
	GIF       = "image/gif"
	WebP      = "image/webp"
	MP4       = "video/mp4"
	QuickTime = "video/quicktime"
	WebM      = "video/webm"
	Matroska  = "video/x-matroska"
	PDF       = "application/pdf"
	Zip       = "application/zip"
	Octet     = "application/octet-stream"
)

// Detect returns the media type of a known image, video or document signature, or "" when the head matches none.
func Detect(head []byte) string {
	switch {
	case len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF:
		return JPEG
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return PNG
	case bytes.HasPrefix(head, []byte("GIF87a")), bytes.HasPrefix(head, []byte("GIF89a")):
		return GIF
	case len(head) >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")):
		return WebP
	case len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp")):
		switch string(head[8:12]) {
		case "qt  ":
			return QuickTime
		case "heic", "heix", "mif1", "msf1", "avif", "avis":
			// HEIF/AVIF images share the ISO container; they are not videos and not decodable here.
			return ""
		}
		return MP4
	case bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3}):
		if bytes.Contains(head[:min(len(head), 64)], []byte("webm")) {
			return WebM
		}
		return Matroska
	case bytes.HasPrefix(head, []byte("%PDF-")):
		return PDF
	case bytes.HasPrefix(head, []byte("PK\x03\x04")):
		return Zip
	}
	return ""
}

// IsImage reports whether the image pipeline decodes the type.
func IsImage(contentType string) bool {
	return contentType == JPEG || contentType == PNG || contentType == GIF || contentType == WebP
}

// IsVideo reports whether the type is a video container that ffprobe/ffmpeg read.
func IsVideo(contentType string) bool {
	return contentType == MP4 || contentType == QuickTime || contentType == WebM || contentType == Matroska
}

// File returns the stored type of an arbitrary file: a known signature, else the standard library's content
// sniffing (still byte based), reduced to the bare media type.
func File(head []byte) string {
	if t := Detect(head); t != "" {
		return t
	}
	t, _, err := mime.ParseMediaType(http.DetectContentType(head))
	if err != nil || t == "" || len(t) > 100 {
		return Octet
	}
	return t
}

// Ext returns the object key extension for a stored type.
func Ext(contentType string) string {
	switch contentType {
	case JPEG:
		return "jpg"
	case PNG:
		return "png"
	case GIF:
		return "gif"
	case WebP:
		return "webp"
	case MP4:
		return "mp4"
	case QuickTime:
		return "mov"
	case WebM:
		return "webm"
	case Matroska:
		return "mkv"
	case PDF:
		return "pdf"
	case Zip:
		return "zip"
	}
	return "bin"
}

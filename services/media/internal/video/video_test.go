package video

import (
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMissingToolsAreUnavailable(t *testing.T) {
	tool := New("/nonexistent/ffprobe", "/nonexistent/ffmpeg")
	if tool.Available() {
		t.Fatal("missing binaries reported available")
	}
	if _, err := tool.Probe(context.Background(), "x", "video/mp4"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if Demuxer("video/webm") != "matroska" || Demuxer("video/mp4") != "mov" || Demuxer("video/quicktime") != "mov" {
		t.Fatal("demuxer")
	}
}

// MakeSample writes a 1-second 64x48 MP4 with ffmpeg, or skips when ffmpeg is not installed.
func makeSample(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	path := filepath.Join(t.TempDir(), "sample.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=size=64x48:rate=10:duration=1", "-pix_fmt", "yuv420p", "-y", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skip("ffmpeg cannot encode a sample: " + string(out))
	}
	return path
}

func TestProbeAndPoster(t *testing.T) {
	path := makeSample(t)
	tool := New("ffprobe", "ffmpeg")
	if !tool.Available() {
		t.Skip("ffprobe not installed")
	}
	info, err := tool.Probe(context.Background(), path, "video/mp4")
	if err != nil || info.Width != 64 || info.Height != 48 || info.DurationMS < 900 || info.DurationMS > 1100 {
		t.Fatal("probe", info, err)
	}
	out := filepath.Join(t.TempDir(), "poster.jpg")
	if err := tool.Poster(context.Background(), path, "video/mp4", out); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, format, err := image.DecodeConfig(f)
	if err != nil || format != "jpeg" || cfg.Width != 64 || cfg.Height != 48 {
		t.Fatal("poster", format, err)
	}
	// Not a video: the forced demuxer refuses it instead of guessing another format.
	bogus := filepath.Join(t.TempDir(), "bogus.mp4")
	_ = os.WriteFile(bogus, []byte("#EXTM3U\n#EXT-X-TARGETDURATION:1\nhttp://169.254.169.254/x.ts\n"), 0o600)
	if _, err := tool.Probe(context.Background(), bogus, "video/mp4"); !errors.Is(err, ErrFailed) {
		t.Fatal("playlist accepted", err)
	}
}

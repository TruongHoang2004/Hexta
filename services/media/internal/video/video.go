// Package video probes a video and extracts a poster frame with ffprobe/ffmpeg. Calls run one at a time, single
// threaded, with a timeout, on local files only (protocol whitelist "file", demuxer forced from the sniffed type).
package video

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os/exec"
	"strconv"
	"sync"
	"time"
)

// Timeout bounds each ffprobe or ffmpeg run.
const Timeout = 30 * time.Second

// MaxPixels caps the decoder's frame size (ffmpeg -max_pixels); larger videos keep their original without poster.
const MaxPixels = "16000000"

var ErrUnavailable = errors.New("ffmpeg unavailable")
var ErrFailed = errors.New("video tool failed")

type Tool struct {
	ffprobe, ffmpeg string
	mu              sync.Mutex
}

// New resolves the binaries; a missing binary leaves the tool unavailable (videos are then kept without poster).
func New(ffprobe, ffmpeg string) *Tool {
	t := &Tool{}
	if p, err := exec.LookPath(ffprobe); err == nil {
		t.ffprobe = p
	}
	if p, err := exec.LookPath(ffmpeg); err == nil {
		t.ffmpeg = p
	}
	return t
}

func (t *Tool) Available() bool { return t != nil && t.ffprobe != "" && t.ffmpeg != "" }

// Demuxer maps a sniffed video type to the ffmpeg input format, so a crafted file cannot select a playlist demuxer.
func Demuxer(contentType string) string {
	switch contentType {
	case "video/webm", "video/x-matroska":
		return "matroska"
	}
	return "mov"
}

type Info struct {
	Width, Height, DurationMS int
}

// Probe reads the first video stream's size and the container duration.
func (t *Tool) Probe(ctx context.Context, path, contentType string) (Info, error) {
	if !t.Available() {
		return Info{}, ErrUnavailable
	}
	out, err := t.run(ctx, t.ffprobe, "-v", "error", "-protocol_whitelist", "file", "-max_pixels", MaxPixels, "-f", Demuxer(contentType),
		"-select_streams", "v:0", "-show_entries", "stream=width,height:format=duration", "-of", "json", "file:"+path)
	if err != nil {
		return Info{}, err
	}
	var parsed struct {
		Streams []struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if json.Unmarshal(out, &parsed) != nil || len(parsed.Streams) == 0 {
		return Info{}, ErrFailed
	}
	info := Info{Width: parsed.Streams[0].Width, Height: parsed.Streams[0].Height}
	if d, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil && d > 0 && d < math.MaxInt32/1000 {
		info.DurationMS = int(d * 1000)
	}
	return info, nil
}

// Poster writes the first frame of path as a JPEG to out.
func (t *Tool) Poster(ctx context.Context, path, contentType, out string) error {
	if !t.Available() {
		return ErrUnavailable
	}
	_, err := t.run(ctx, t.ffmpeg, "-nostdin", "-v", "error", "-threads", "1", "-protocol_whitelist", "file",
		"-max_pixels", MaxPixels, "-f", Demuxer(contentType), "-i", "file:"+path, "-map", "0:v:0", "-frames:v", "1", "-an", "-sn", "-dn",
		"-c:v", "mjpeg", "-f", "image2", "-update", "1", "-y", "file:"+out)
	return err
}

func (t *Tool) run(ctx context.Context, bin string, args ...string) ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = []string{} // no inherited secrets in the child process
	out, err := cmd.Output()
	if err != nil {
		return nil, ErrFailed
	}
	return out, nil
}

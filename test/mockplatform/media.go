package mockplatform

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Media kinds a simulated customer can send. MediaImage predates the others and keeps its value.
const (
	MediaImage = "image"
	MediaVideo = "video"
	MediaFile  = "file"
)

//go:embed fixtures
var fixtures embed.FS

// fixture is one file the mock serves as provider-hosted media.
type fixture struct {
	Name        string
	Path        string // Telegram getFile file_path
	FileID      string // Telegram file_id
	ContentType string
	Filename    string
}

var (
	fixturePhoto  = fixture{Name: "photo.jpg", Path: "photos/photo.jpg", FileID: "mock-photo", ContentType: "image/jpeg"}
	fixtureVideo  = fixture{Name: "clip.mp4", Path: "videos/clip.mp4", FileID: "mock-video", ContentType: "video/mp4"}
	fixtureFile   = fixture{Name: "pricelist.pdf", Path: "documents/pricelist.pdf", FileID: "mock-document", ContentType: "application/pdf", Filename: "bang-gia.pdf"}
	fixtureAvatar = fixture{Name: "avatar.jpg", Path: "profile_photos/avatar.jpg", FileID: "mock-avatar", ContentType: "image/jpeg"}
	allFixtures   = []fixture{fixturePhoto, fixtureVideo, fixtureFile, fixtureAvatar}
	mediaFixtures = map[string]fixture{MediaImage: fixturePhoto, MediaVideo: fixtureVideo, MediaFile: fixtureFile}
)

func fixtureBytes(f fixture) []byte {
	data, err := fixtures.ReadFile("fixtures/" + f.Name)
	if err != nil {
		panic("mockplatform: missing fixture " + f.Name)
	}
	return data
}

func fixtureByName(name string) (fixture, bool) {
	for _, f := range allFixtures {
		if f.Name == name {
			return f, true
		}
	}
	return fixture{}, false
}

func fixtureByFileID(id string) (fixture, bool) {
	if id == "mock-file" { // the original image fixture ID used by older scripts
		return fixturePhoto, true
	}
	for _, f := range allFixtures {
		if f.FileID == id {
			return f, true
		}
	}
	return fixture{}, false
}

func fixtureByPath(path string) (fixture, bool) {
	for _, f := range allFixtures {
		if f.Path == path {
			return f, true
		}
	}
	return fixture{}, false
}

func serveFixture(w http.ResponseWriter, f fixture) {
	data := fixtureBytes(f)
	w.Header().Set("Content-Type", f.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

// mediaFile serves GET /media/{name}: the CDN-style URL Facebook attachments and profile pictures point to.
func (s *Server) mediaFile(w http.ResponseWriter, r *http.Request) {
	f, ok := fixtureByName(r.PathValue("name"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.count("media.download." + f.Name)
	serveFixture(w, f)
}

// telegramFile serves GET /file/bot<token>/<file_path>, the Bot API file download URL.
func (s *Server) telegramFile(w http.ResponseWriter, r *http.Request, bot, path string) {
	if botToken.FindStringSubmatch(bot) == nil {
		http.NotFound(w, r)
		return
	}
	f, ok := fixtureByPath(path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.count("telegram.file." + f.Name)
	serveFixture(w, f)
}

// facebookMediaURL is the https URL a Facebook attachment or profile picture points to. Without a configured
// MediaURL the attachment keeps the unreachable placeholder URL older runs used.
func (s *Server) facebookMediaURL(f fixture, tag string) string {
	if s.cfg.MediaURL == "" {
		return "https://example.invalid/" + f.Name
	}
	return s.cfg.MediaURL + "/media/" + f.Name + "?m=" + url.QueryEscape(tag)
}

// Attachment is what the mock received for an outbound media send: the provider fetched URL's content summary.
// The URL itself is never stored (it is a presigned storage URL).
type Attachment struct {
	Kind        string `json:"kind"`
	URLHost     string `json:"url_host"`
	Fetched     bool   `json:"fetched"`
	FetchStatus int    `json:"fetch_status"`
	ContentType string `json:"content_type,omitempty"`
	Bytes       int64  `json:"bytes,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
}

// maxFetchBytes bounds an outbound media download (Telegram's URL send limit is 20 MB, Meta's 25 MB).
const maxFetchBytes = 25 << 20

// fetchAttachment downloads an outbound media URL the way the provider would, so a send only succeeds when the
// presigned URL is actually reachable and serves content.
func (s *Server) fetchAttachment(ctx context.Context, kind, raw string) Attachment {
	a := Attachment{Kind: kind}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return a
	}
	a.URLHost = u.Host
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return a
	}
	res, err := s.client.Do(req)
	if err != nil {
		return a
	}
	defer res.Body.Close()
	a.FetchStatus = res.StatusCode
	if res.StatusCode != http.StatusOK {
		return a
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(res.Body, maxFetchBytes+1))
	if err != nil || n > maxFetchBytes || n == 0 {
		return a
	}
	a.Fetched, a.Bytes, a.SHA256 = true, n, hex.EncodeToString(h.Sum(nil))
	a.ContentType = strings.TrimSpace(strings.Split(res.Header.Get("Content-Type"), ";")[0])
	return a
}

// facebookProfile serves GET /{version}/{psid}?fields=...: the Messenger User Profile API for a Page token.
func (s *Server) facebookProfile(w http.ResponseWriter, r *http.Request) {
	token := bearer(r)
	s.mu.Lock()
	known := false
	for _, p := range s.pages {
		if p.token == token {
			known = true
		}
	}
	s.mu.Unlock()
	if !known {
		graphError(w, http.StatusBadRequest, 190, 0)
		return
	}
	psid := r.PathValue("psid")
	s.count("facebook.profile")
	writeJSON(w, http.StatusOK, map[string]string{"id": psid, "name": "Khách Facebook " + suffix(psid), "first_name": "Khách", "last_name": "Facebook", "profile_pic": s.facebookMediaURL(fixtureAvatar, psid)})
}

func suffix(id string) string {
	if len(id) > 4 {
		return id[len(id)-4:]
	}
	return id
}

package mockplatform

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Page publishing for local runs: feed, photos, videos and Reels. Two words in a post's text steer it:
// "mock:deny" refuses the post for a missing permission, "mock:slow" keeps a video processing for mockSlowVideo.
const mockSlowVideo = 45 * time.Second

type mockVideo struct {
	reel, published bool
	ready           time.Time
}

// publishing serves POST /{version}/{page}/{edge} for the publishing edges, and the Reel upload host's
// /video-upload/{version}/{video}, which has the same shape.
func (s *Server) publishing(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("version") == "video-upload" {
		s.reelUpload(w, r)
		return
	}
	s.mu.Lock()
	page := s.pageFor(r)
	s.mu.Unlock()
	if page == nil {
		s.count("facebook.publish.auth_rejected")
		graphError(w, http.StatusBadRequest, 190, 0)
		return
	}
	if r.ParseForm() != nil {
		graphError(w, http.StatusBadRequest, 100, 0)
		return
	}
	edge := r.PathValue("edge")
	text := r.PostForm.Get("message") + r.PostForm.Get("description")
	if strings.Contains(text, "mock:deny") {
		s.count("facebook.publish.denied")
		graphError(w, http.StatusForbidden, 200, 0)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	id := strconv.FormatInt(900000000+s.seq, 10)
	switch edge {
	case "feed":
		s.counters["facebook.publish.feed"]++
		writeJSON(w, http.StatusOK, map[string]string{"id": page.ID + "_" + id})
	case "photos":
		if r.PostForm.Get("url") == "" {
			graphError(w, http.StatusBadRequest, 100, 0)
			return
		}
		result := map[string]string{"id": id}
		if r.PostForm.Get("published") != "false" {
			s.counters["facebook.publish.photo"]++
			result["post_id"] = page.ID + "_" + id
		}
		writeJSON(w, http.StatusOK, result)
	case "videos":
		if r.PostForm.Get("file_url") == "" {
			graphError(w, http.StatusBadRequest, 100, 0)
			return
		}
		s.counters["facebook.publish.video"]++
		s.videos[id] = &mockVideo{published: true, ready: readyAt(text)}
		writeJSON(w, http.StatusOK, map[string]string{"id": id})
	case "video_reels":
		if r.PostForm.Get("upload_phase") == "start" {
			s.videos[id] = &mockVideo{reel: true}
			writeJSON(w, http.StatusOK, map[string]string{"video_id": id, "upload_url": "ignored"})
			return
		}
		video := s.videos[r.PostForm.Get("video_id")]
		if video == nil || !video.reel {
			graphError(w, http.StatusBadRequest, 100, 0)
			return
		}
		s.counters["facebook.publish.reel"]++
		video.published, video.ready = true, readyAt(text)
		writeJSON(w, http.StatusOK, map[string]bool{"success": true})
	default:
		graphError(w, http.StatusNotFound, 100, 0)
	}
}

func readyAt(text string) time.Time {
	if strings.Contains(text, "mock:slow") {
		return time.Now().Add(mockSlowVideo)
	}
	return time.Now().Add(2 * time.Second)
}

func (s *Server) reelUpload(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	video := s.videos[r.PathValue("edge")]
	s.mu.Unlock()
	if video == nil || r.Header.Get("file_url") == "" || !strings.HasPrefix(r.Header.Get("Authorization"), "OAuth ") {
		graphError(w, http.StatusBadRequest, 100, 0)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// videoStatus answers GET /{version}/{video}?fields=status.
func (s *Server) videoStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	video := s.videos[r.PathValue("psid")]
	if video == nil {
		graphError(w, http.StatusNotFound, 100, 0)
		return
	}
	status := map[string]any{"video_status": "processing"}
	if video.published && time.Now().After(video.ready) {
		status["video_status"] = "ready"
		if video.reel {
			status["publishing_phase"] = map[string]string{"status": "completed", "publish_status": "published"}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status})
}

package mockplatform

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"
)

// savedState is the state file: Telegram bots with their webhook registrations, and the last update ID handed out.
// It holds webhook secrets, so it is written with mode 0600 and must stay out of version control.
type savedState struct {
	Version  int        `json:"version"`
	UpdateID int64      `json:"update_id"`
	Bots     []savedBot `json:"bots"`
}

type savedBot struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	WebhookSet bool   `json:"webhook_set"`
	WebhookURL string `json:"webhook_url,omitempty"`
	Secret     string `json:"secret,omitempty"`
}

// loadState restores bots and webhooks from cfg.StateFile, if it exists. Update IDs start at the current time in
// microseconds (or the saved ID when higher), so a restarted mock never reuses a message ID the connector already
// accepted for a connection, even when the last IDs were not saved.
func (s *Server) loadState() error {
	s.updateID = time.Now().UnixMicro()
	data, err := os.ReadFile(s.cfg.StateFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var saved savedState
	if err := json.Unmarshal(data, &saved); err != nil {
		return errors.New("mock state file is not valid JSON")
	}
	if saved.UpdateID > s.updateID {
		s.updateID = saved.UpdateID
	}
	for _, b := range saved.Bots {
		if b.ID == "" {
			continue
		}
		s.bots[b.ID] = &Bot{ID: b.ID, Username: b.Username, WebhookSet: b.WebhookSet, webhookURL: b.WebhookURL, secret: b.Secret}
	}
	return nil
}

// saveState writes the bots and webhooks atomically (temporary file, then rename). Saves are serialized so an older
// snapshot never replaces a newer one. A failure is logged without contents and the mock keeps running in memory.
func (s *Server) saveState() {
	if s.cfg.StateFile == "" {
		return
	}
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	saved := savedState{Version: 1, UpdateID: s.updateID, Bots: make([]savedBot, 0, len(s.bots))}
	for _, b := range s.bots {
		saved.Bots = append(saved.Bots, savedBot{ID: b.ID, Username: b.Username, WebhookSet: b.WebhookSet, WebhookURL: b.webhookURL, Secret: b.secret})
	}
	s.mu.Unlock()
	if err := writeFileAtomic(s.cfg.StateFile, saved); err != nil {
		log.Printf("mock state not saved: %v", err)
	}
}

func writeFileAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".mockplatform-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

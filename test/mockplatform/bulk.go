package mockplatform

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Bulk limits keep a runaway request from flooding a shared environment.
const (
	maxBulkCount     = 100000
	maxBulkRate      = 500
	maxBulkCustomers = 10000
	maxRunningJobs   = 4
	maxKeptJobs      = 20
)

var defaultTexts = []string{
	"Shop ơi áo thun basic còn size M màu trắng không?", "Quần jean slim size 32 giá bao nhiêu vậy?",
	"Giày sneaker trắng size 41 còn hàng không shop?", "Ốp lưng iPhone 15 màu đen còn không bạn?",
	"Tai nghe Bluetooth pin dùng được bao lâu?", "Balo laptop 15.6 inch có chống nước không?",
	"Ship về Đà Nẵng mất mấy ngày vậy shop?", "Phí ship bao nhiêu? Có freeship không?",
	"Mình muốn đặt 2 áo thun trắng size L.", "Cho mình đổi giày size 41 sang 40 được không?",
	"Shop có giảm giá khi mua nhiều không?", "Cho mình nói chuyện với nhân viên.",
	"Mình muốn khiếu nại đơn hàng bị giao trễ.", "Có thanh toán khi nhận hàng không ạ?",
	"Alo", "Shop còn mở cửa không?", "Giá tai nghe bao nhiêu vậy?", "Đơn của mình bao giờ giao vậy shop?",
}

type bulkRequest struct {
	Platform  string   `json:"platform"`
	AccountID string   `json:"account_id"`
	Count     int      `json:"count"`
	Rate      float64  `json:"rate"`
	Customers int      `json:"customers"`
	Texts     []string `json:"texts"`
}

// bulkView is the JSON state of one bulk send.
type bulkView struct {
	ID        string      `json:"id"`
	Request   bulkRequest `json:"request"`
	State     string      `json:"state"` // running, done, cancelled
	Sent      int         `json:"sent"`
	Accepted  int         `json:"accepted"`
	Failed    int         `json:"failed"`
	StartedAt time.Time   `json:"started_at"`
	EndedAt   *time.Time  `json:"ended_at,omitempty"`
}

// bulkJob is one running or finished bulk send; mu guards the embedded counters and state.
type bulkJob struct {
	bulkView
	cancel context.CancelFunc
	mu     sync.Mutex
}

func (j *bulkJob) view() bulkView {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.bulkView
}

func (s *Server) startBulk(w http.ResponseWriter, r *http.Request) {
	var req bulkRequest
	if !decodeJSON(r, &req) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if req.Customers <= 0 {
		req.Customers = 10
	}
	if req.Rate <= 0 {
		req.Rate = 5
	}
	switch {
	case req.Platform != "facebook" && req.Platform != "telegram", req.AccountID == "":
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "platform (facebook|telegram) and account_id are required"})
		return
	case req.Count < 1 || req.Count > maxBulkCount, req.Rate > maxBulkRate, req.Customers > maxBulkCustomers:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("count 1-%d, rate up to %d/s, customers up to %d", maxBulkCount, maxBulkRate, maxBulkCustomers)})
		return
	}
	var texts []string
	for _, t := range req.Texts {
		if t = strings.TrimSpace(t); t != "" && len([]rune(t)) <= 4000 {
			texts = append(texts, t)
		}
	}
	if len(texts) == 0 {
		texts = defaultTexts
	}
	req.Texts = texts
	// Reject before starting when the very first message would be refused (unknown account, bad platform state).
	probe := s.accountReady(req.Platform, req.AccountID)
	if probe != nil {
		writeJSON(w, probe.code, map[string]string{"error": probe.msg})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &bulkJob{bulkView: bulkView{ID: randomHex(6), Request: req, State: "running", StartedAt: time.Now()}, cancel: cancel}
	s.mu.Lock()
	running := 0
	for _, j := range s.jobs {
		if j.view().State == "running" {
			running++
		}
	}
	if running >= maxRunningJobs {
		s.mu.Unlock()
		cancel()
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many bulk jobs running; cancel one first"})
		return
	}
	s.jobs = append(s.jobs, job)
	// Forget the oldest finished jobs beyond maxKeptJobs; running jobs stay listed so they can still be cancelled.
	for extra := len(s.jobs) - maxKeptJobs; extra > 0; extra-- {
		for i, j := range s.jobs {
			if j.view().State != "running" {
				s.jobs = append(s.jobs[:i:i], s.jobs[i+1:]...)
				break
			}
		}
	}
	s.mu.Unlock()
	go s.runBulk(ctx, job)
	writeJSON(w, http.StatusAccepted, job.view())
}

// accountReady reports why a customer message to the account would be refused right now, or nil.
func (s *Server) accountReady(platform, account string) *customerError {
	if platform == "telegram" {
		s.mu.Lock()
		b := s.bots[account]
		ok := b != nil && b.webhookURL != ""
		s.mu.Unlock()
		if !ok {
			return &customerError{http.StatusConflict, "bot is unknown or has no webhook; connect it in Hexta first"}
		}
		return nil
	}
	s.mu.Lock()
	known, subscribed := false, false
	for _, p := range s.pages {
		if p.ID == account {
			known, subscribed = true, p.Subscribed
		}
	}
	s.mu.Unlock()
	if (known && subscribed) || (!known && s.directFacebook(account)) {
		return nil
	}
	return &customerError{http.StatusConflict, "page is unknown or not subscribed; connect it in Hexta first"}
}

// runBulk sends the job's messages open-loop at the requested rate, so a slow connector shows up as failures or a
// growing backlog instead of silently lowering the rate.
func (s *Server) runBulk(ctx context.Context, job *bulkJob) {
	req := job.Request
	sem := make(chan struct{}, 32)
	var wg sync.WaitGroup
	start := time.Now()
loop:
	for i := 0; i < req.Count; i++ {
		select {
		case <-ctx.Done():
			break loop
		case <-time.After(time.Until(start.Add(time.Duration(float64(i) / req.Rate * float64(time.Second))))):
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			break loop
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			customer := fmt.Sprintf("8%09d", i%req.Customers)
			if req.Platform == "telegram" {
				customer = fmt.Sprint(7000000000 + i%req.Customers)
			}
			status, _, cerr := s.deliverCustomer(req.Platform, customerInput{AccountID: req.AccountID, Customer: customer, Text: req.Texts[i%len(req.Texts)]})
			job.mu.Lock()
			job.Sent++
			if cerr == nil && status >= 200 && status < 300 {
				job.Accepted++
			} else {
				job.Failed++
			}
			job.mu.Unlock()
		}(i)
	}
	wg.Wait()
	now := time.Now()
	job.mu.Lock()
	job.State = "done"
	if ctx.Err() != nil {
		job.State = "cancelled"
	}
	job.EndedAt = &now
	job.mu.Unlock()
}

func (s *Server) listBulk(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	jobs := append([]*bulkJob(nil), s.jobs...)
	s.mu.Unlock()
	out := make([]bulkView, 0, len(jobs))
	for i := len(jobs) - 1; i >= 0; i-- {
		out = append(out, jobs[i].view())
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": out})
}

func (s *Server) cancelBulk(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	var job *bulkJob
	for _, j := range s.jobs {
		if j.ID == r.PathValue("id") {
			job = j
		}
	}
	s.mu.Unlock()
	if job == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown job"})
		return
	}
	job.cancel()
	writeJSON(w, http.StatusOK, job.view())
}

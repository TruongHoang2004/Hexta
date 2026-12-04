package mockplatform

import (
	"context"
	"net/http"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// Account is one connected channel a tenant can be messaged through.
type Account struct {
	Platform string `json:"platform"`
	ID       string `json:"id"`
	Label    string `json:"label"`
	Ready    bool   `json:"ready"`
	Note     string `json:"note,omitempty"`
}

// TenantInfo is a tenant with the channels the console can send to.
type TenantInfo struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Accounts []Account `json:"accounts"`
}

type tenantSnapshot struct {
	at      time.Time
	tenants []TenantInfo
	direct  map[string]bool // enabled Facebook Page IDs found in the connector database
	source  string
	err     string
}

const tenantTTL = 5 * time.Second

// snapshot returns the cached tenant list, refreshing it from the databases (or the mock's own state) when stale.
func (s *Server) snapshot(ctx context.Context) tenantSnapshot {
	s.mu.Lock()
	cached := s.tenantCache
	s.mu.Unlock()
	if !cached.at.IsZero() && time.Since(cached.at) < tenantTTL {
		return cached
	}
	next := tenantSnapshot{at: time.Now(), direct: map[string]bool{}, source: "mock"}
	rows := map[string][]Account{}
	names := map[string]string{}
	if s.cfg.ConnectorDB != "" {
		next.source = "database"
		if err := s.readConnections(ctx, rows, names, next.direct); err != nil {
			next.err = "connector database unreachable"
		}
	}
	s.mu.Lock()
	pages := map[string]*Page{}
	for _, p := range s.pages {
		pages[p.ID] = p
	}
	bots := map[string]*Bot{}
	for _, b := range s.bots {
		bots[b.ID] = b
	}
	s.mu.Unlock()
	if next.source == "mock" {
		var all []Account
		for _, p := range pages {
			all = append(all, Account{Platform: "facebook", ID: p.ID, Label: "Facebook · " + p.Name, Ready: p.Subscribed, Note: notReady(p.Subscribed)})
		}
		for _, b := range bots {
			all = append(all, Account{Platform: "telegram", ID: b.ID, Label: "Telegram · @" + b.Username, Ready: b.WebhookSet, Note: notReady(b.WebhookSet)})
		}
		rows["mock"] = all
		names["mock"] = "All mock accounts"
	} else {
		for tenant, accounts := range rows {
			for i, a := range accounts {
				switch a.Platform {
				case "facebook":
					if p, ok := pages[a.ID]; ok {
						rows[tenant][i].Ready, rows[tenant][i].Label = p.Subscribed, "Facebook · "+p.Name
					} else {
						rows[tenant][i].Ready = true
					}
				case "telegram":
					if b, ok := bots[a.ID]; ok && b.WebhookSet {
						rows[tenant][i].Ready, rows[tenant][i].Label = true, "Telegram · @"+b.Username
					} else {
						rows[tenant][i].Note = "bot is not registered with this mock; Telegram needs the webhook secret"
					}
				}
			}
		}
	}
	for id, accounts := range rows {
		sort.Slice(accounts, func(i, j int) bool { return accounts[i].Label < accounts[j].Label })
		name := names[id]
		if name == "" {
			name = id
		}
		next.tenants = append(next.tenants, TenantInfo{ID: id, Name: name, Accounts: accounts})
	}
	sort.Slice(next.tenants, func(i, j int) bool { return next.tenants[i].Name < next.tenants[j].Name })
	s.mu.Lock()
	s.tenantCache = next
	s.mu.Unlock()
	return next
}

func notReady(ok bool) string {
	if ok {
		return ""
	}
	return "not connected in Hexta yet"
}

// readConnections loads enabled connections from the connector database and tenant names from the API database.
func (s *Server) readConnections(ctx context.Context, rows map[string][]Account, names map[string]string, direct map[string]bool) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, s.cfg.ConnectorDB)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	res, err := conn.Query(ctx, `select tenant_id, platform, account_id from connector.connections where enabled order by platform, account_id`)
	if err != nil {
		return err
	}
	for res.Next() {
		var tenant, platform, account string
		if err := res.Scan(&tenant, &platform, &account); err != nil {
			return err
		}
		rows[tenant] = append(rows[tenant], Account{Platform: platform, ID: account, Label: platform + " · " + account})
		if platform == "facebook" {
			direct[account] = true
		}
	}
	res.Close()
	if s.cfg.APIDB == "" {
		return res.Err()
	}
	api, err := pgx.Connect(ctx, s.cfg.APIDB)
	if err != nil {
		return nil // names are cosmetic
	}
	defer api.Close(context.Background())
	nr, err := api.Query(ctx, `select id, name from tenants`)
	if err != nil {
		return nil
	}
	defer nr.Close()
	for nr.Next() {
		var id, name string
		if nr.Scan(&id, &name) == nil {
			names[id] = name
		}
	}
	return nil
}

// directFacebook reports whether pageID is an enabled Facebook connection known from the connector database.
func (s *Server) directFacebook(pageID string) bool {
	if s.cfg.ConnectorDB == "" {
		return false
	}
	return s.snapshot(context.Background()).direct[pageID]
}

func (s *Server) listTenants(w http.ResponseWriter, r *http.Request) {
	snap := s.snapshot(r.Context())
	if snap.tenants == nil {
		snap.tenants = []TenantInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"source": snap.source, "error": snap.err, "tenants": snap.tenants})
}

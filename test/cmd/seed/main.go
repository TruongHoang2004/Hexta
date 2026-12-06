// Command seed creates three simulated businesses on a deployed Hexta environment, by URL only, for the RQ1
// (multi-tenant isolation and transactional integrity) UI demo. Each business gets an owner, invited staff,
// priced / free (price 0) / unpriced products, customers, knowledge documents, an active reply script, a two-step
// workflow (one acceptance step, one direct step) and three orders: confirmed with a work item, a ready draft and
// an incomplete draft.
//
// Every catalog, name, phone number and address is invented for the demo; no business data was copied.
//
// Accounts are fresh @example.test addresses suffixed with the run id. Their shared password is generated per run
// and written only to the -out file (mode 0600), never to stdout. The environment must auto-approve tenant requests.
//
//	go run ./cmd/seed -api https://app.hexta.org -out ../seed-accounts.json
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

type product struct {
	Name, Description, Category, SKU, Variant string
	Price                                     *string // nil: unpriced (price field omitted)
}

type customer struct{ Name, Phone, Email, Address string }

type doc struct{ Title, Body string }

type script struct {
	Name     string
	Triggers []string
	Answer   string
}

type step struct{ Name, Mode string }

type business struct {
	Key       string // short id used in emails and slugs
	Name      string
	Staff     int
	Products  []product
	Customers []customer // the first two have contact details and are used by the confirmable orders
	Docs      []doc
	Scripts   []script
	Workflow  string
	Steps     []step
	// Order lines by product index; the ready orders use Priced, the incomplete draft uses Unpriced.
	Priced, Gift, Unpriced int
}

func price(v string) *string { return &v }

var businesses = []business{
	{
		Key: "garden", Name: "Nhà vườn Lộc Xanh (mô phỏng)", Staff: 2,
		Products: []product{
			{"Cây giống bưởi Diễn", "Cây ghép, cao 60–80 cm, bầu đất.", "Cây giống", "GD-BUOI-60", "Bầu 60–80 cm", price("85000")},
			{"Cây giống cam Canh", "Cây ghép mắt, 1 năm tuổi.", "Cây giống", "GD-CAM-1Y", "1 năm tuổi", price("65000")},
			{"Cây kim ngân để bàn", "Chậu sứ trắng, cao 30 cm.", "Cây cảnh", "GD-KIMNGAN-30", "Chậu sứ 30 cm", price("180000")},
			{"Cây tùng la hán bonsai", "Dáng trực, tuổi cây khoảng 8 năm; giá theo dáng.", "Cây cảnh", "GD-TUNG-BONSAI", "Dáng trực", nil},
			{"Túi phân trùn quế 1 kg", "Quà tặng kèm đơn cây giống.", "Quà tặng", "GD-GIFT-PHAN", "Túi 1 kg", price("0")},
		},
		Customers: []customer{
			{"Nguyễn Văn An", "0900000101", "", "Xã Đa Tốn, Gia Lâm, Hà Nội"},
			{"Trần Thị Bình", "0900000102", "binh.tran@example.test", "Phường Long Biên, Hà Nội"},
			{"Khách hỏi bonsai", "", "", ""},
		},
		Docs: []doc{
			{"Hướng dẫn trồng cây giống", "Cây giống ghép nên trồng vào đầu mùa mưa. Đào hố 60x60 cm, bón lót phân hữu cơ, tưới đẫm sau khi trồng và che nắng 7 ngày đầu. Nhà vườn hỗ trợ tư vấn chăm sóc miễn phí qua tin nhắn."},
			{"Chính sách giao cây", "Giao trong nội thành Hà Nội trong 1–2 ngày. Cây giống được bọc bầu và che lá khi vận chuyển. Cây chết trong 7 ngày đầu do vận chuyển được đổi cây mới. Bonsai báo giá riêng theo dáng, cần xem cây trực tiếp hoặc qua video."},
		},
		Scripts:  []script{{"Giờ mở cửa nhà vườn", []string{"giờ mở cửa", "mấy giờ mở cửa"}, "Nhà vườn mở cửa từ 7h đến 18h hằng ngày, kể cả cuối tuần ạ."}},
		Workflow: "Chuẩn bị và giao cây",
		Steps:    []step{{"Bứng và đóng bầu cây", "acceptance"}, {"Giao cây cho khách", "direct"}},
		Priced:   0, Gift: 4, Unpriced: 3,
	},
	{
		Key: "phone", Name: "Phụ kiện điện thoại Minh Tâm (mô phỏng)", Staff: 2,
		Products: []product{
			{"Điện thoại Android 6.5 inch", "RAM 8 GB, bộ nhớ 128 GB, bảo hành 12 tháng.", "Điện thoại", "PH-AND-128", "8/128 GB đen", price("4990000")},
			{"Cáp sạc USB-C 1 m", "Sạc nhanh 60 W, vỏ dù.", "Phụ kiện", "PH-CAB-C1M", "1 m", price("120000")},
			{"Ốp lưng chống sốc", "Silicon trong suốt.", "Phụ kiện", "PH-OP-CLEAR", "Trong suốt", price("90000")},
			{"Điện thoại cũ thu lại", "Máy khách bán lại; giá theo tình trạng máy.", "Máy cũ", "PH-USED-TRADE", "Theo tình trạng", nil},
			{"Miếng dán màn hình", "Tặng kèm khi mua điện thoại.", "Quà tặng", "PH-GIFT-GLASS", "Cường lực", price("0")},
		},
		Customers: []customer{
			{"Lê Minh Châu", "0900000201", "", "Quận Cầu Giấy, Hà Nội"},
			{"Phạm Quốc Dũng", "", "dung.pham@example.test", "Quận Hai Bà Trưng, Hà Nội"},
			{"Khách hỏi thu máy cũ", "", "", ""},
		},
		Docs: []doc{
			{"Chính sách bảo hành", "Điện thoại mới bảo hành 12 tháng tại cửa hàng, phụ kiện bảo hành 3 tháng. Lỗi nhà sản xuất trong 7 ngày đầu được đổi máy mới. Không bảo hành máy rơi vỡ, vào nước."},
			{"Thu cũ đổi mới", "Cửa hàng thu lại điện thoại cũ theo tình trạng máy; nhân viên kiểm tra và báo giá trực tiếp. Giá thu được trừ vào đơn mua máy mới."},
		},
		Scripts:  []script{{"Địa chỉ cửa hàng", []string{"địa chỉ", "shop ở đâu"}, "Cửa hàng mô phỏng, địa chỉ demo: số 1 phố Ví Dụ, Hà Nội; mở cửa 8h–21h ạ."}},
		Workflow: "Kiểm máy và bàn giao",
		Steps:    []step{{"Kiểm tra máy và dán màn hình", "acceptance"}, {"Bàn giao cho khách", "direct"}},
		Priced:   0, Gift: 4, Unpriced: 3,
	},
	{
		Key: "badminton", Name: "Cầu lông Smash Hà Nội (mô phỏng)", Staff: 1,
		Products: []product{
			{"Vợt cầu lông carbon 4U", "Khung carbon, nặng 83 g, căng sẵn 10 kg.", "Vợt", "BM-RKT-4U", "4U xanh", price("1250000")},
			{"Ống cầu lông lông vịt", "Ống 12 quả, tốc độ 77.", "Cầu", "BM-SHT-77", "Tốc độ 77", price("235000")},
			{"Giày cầu lông", "Đế cao su chống trượt.", "Giày", "BM-SHOE-42", "Size 42", price("890000")},
			{"Đan lưới vợt theo yêu cầu", "Giá theo loại cước và số kg.", "Dịch vụ", "BM-STRING-CUSTOM", "Theo yêu cầu", nil},
			{"Quấn cán vợt", "Tặng kèm khi mua vợt.", "Quà tặng", "BM-GIFT-GRIP", "Màu ngẫu nhiên", price("0")},
		},
		Customers: []customer{
			{"Đỗ Thu Hà", "0900000301", "", "Quận Đống Đa, Hà Nội"},
			{"Vũ Hoàng Long", "0900000302", "", "Quận Thanh Xuân, Hà Nội"},
			{"Khách hỏi đan lưới", "", "", ""},
		},
		Docs: []doc{
			{"Tư vấn chọn vợt", "Người mới chơi nên chọn vợt 4U, thân dẻo, cân bằng. Người chơi tấn công chọn vợt nặng đầu. Cửa hàng căng cước miễn phí lần đầu khi mua vợt."},
			{"Đan lưới vợt", "Đan lưới từ 9 đến 13 kg; giá phụ thuộc loại cước, nhân viên báo giá sau khi khách chọn cước. Thời gian đan khoảng 30 phút."},
		},
		Scripts:  []script{{"Căng cước", []string{"căng cước", "đan lưới"}, "Shop đan lưới 9–13 kg, khoảng 30 phút; nhân viên sẽ báo giá theo loại cước ạ."}},
		Workflow: "Căng vợt và giao hàng",
		Steps:    []step{{"Căng cước theo yêu cầu", "acceptance"}, {"Giao hàng", "direct"}},
		Priced:   0, Gift: 4, Unpriced: 3,
	},
}

var (
	apiURL    string
	userAgent string
	client    = &http.Client{Timeout: 60 * time.Second}
)

type account struct {
	Email  string `json:"email"`
	UserID string `json:"user_id"`
	Role   string `json:"role"`
	token  string
}

type result struct {
	Business  string    `json:"business"`
	TenantID  string    `json:"tenant_id"`
	Slug      string    `json:"slug"`
	Accounts  []account `json:"accounts"`
	Products  int       `json:"products"`
	Orders    []string  `json:"orders"`
	WorkItem  string    `json:"work_item_id"`
	Workflow  string    `json:"workflow_version_id"`
	Customers int       `json:"customers"`
}

func main() {
	flag.StringVar(&apiURL, "api", os.Getenv("HEXTA_API_URL"), "API base URL (the host serving /api/v1)")
	// Cloudflare in front of app.hexta.org rejects some default client signatures (error 1010).
	flag.StringVar(&userAgent, "ua", "curl/8.7.1", "User-Agent header")
	out := flag.String("out", "", "file for the generated sign-ins (written with mode 0600); required")
	run := flag.String("run", time.Now().Format("0102-1504"), "run id appended to emails and slugs")
	only := flag.String("only", "", "comma-separated business keys to seed (garden, phone, badminton); default all")
	flag.Parse()
	apiURL = strings.TrimRight(apiURL, "/")
	if apiURL == "" || *out == "" {
		fail("-api (or HEXTA_API_URL) and -out are required")
	}
	password := "Seed-" + randomHex(12) + "9"
	want := map[string]bool{}
	for _, k := range strings.Split(*only, ",") {
		if k = strings.TrimSpace(k); k != "" {
			want[k] = true
		}
	}

	var results []result
	for _, b := range businesses {
		if len(want) > 0 && !want[b.Key] {
			continue
		}
		fmt.Printf("== %s\n", b.Name)
		results = append(results, seed(b, *run, password))
	}
	data, _ := json.MarshalIndent(map[string]any{"api": apiURL, "run": *run, "password": password, "businesses": results}, "", "  ")
	if err := os.WriteFile(*out, data, 0o600); err != nil {
		fail("write %s: %v", *out, err)
	}
	for _, r := range results {
		fmt.Printf("%-40s tenant %s\n", r.Business, r.TenantID)
		for _, a := range r.Accounts {
			fmt.Printf("    %-6s %s\n", a.Role, a.Email)
		}
	}
	fmt.Printf("sign-ins written to %s\n", *out)
}

func seed(b business, run, password string) result {
	slug := b.Key + "-" + strings.ReplaceAll(run, "_", "-")
	owner := register(fmt.Sprintf("owner.%s.%s@example.test", b.Key, run), password, "owner")

	var app struct {
		ID, Status string
		TenantID   string `json:"tenant_id"`
	}
	owner.call("POST", "/tenant-requests", map[string]string{"name": b.Name, "slug": slug}, &app)
	if app.Status != "approved" || app.TenantID == "" {
		fail("tenant request %s is %q: this environment does not auto-approve; review it as a platform operator and rerun", app.ID, app.Status)
	}
	t := func(p string) string { return "/tenants/" + app.TenantID + p }
	res := result{Business: b.Name, TenantID: app.TenantID, Slug: slug, Accounts: []account{*owner}}
	step := func(format string, args ...any) { fmt.Printf("  - "+format+"\n", args...) }

	// Staff join through an email invitation; the API returns the token because it does not send email.
	var staff []*account
	for i := 1; i <= b.Staff; i++ {
		email := fmt.Sprintf("staff%d.%s.%s@example.test", i, b.Key, run)
		var inv struct{ Token string }
		owner.call("POST", t("/invitations"), map[string]string{"email": email}, &inv)
		if inv.Token == "" {
			fail("invitation for %s returned no token", email)
		}
		s := register(email, password, "staff")
		s.call("POST", "/invitations/accept", map[string]string{"token": inv.Token}, nil)
		staff = append(staff, s)
		res.Accounts = append(res.Accounts, *s)
	}
	step("owner and %d staff joined", len(staff))

	var customerIDs []string
	for _, c := range b.Customers {
		var row struct{ ID string }
		owner.call("POST", t("/customers"), map[string]string{"full_name": c.Name, "phone": c.Phone, "email": c.Email, "address": c.Address}, &row)
		customerIDs = append(customerIDs, row.ID)
	}
	res.Customers = len(customerIDs)

	variants := make([]string, len(b.Products))
	for i, p := range b.Products {
		body := map[string]any{"name": p.Name, "description": p.Description, "category": p.Category, "sku": p.SKU, "variant_name": p.Variant}
		if p.Price != nil {
			body["price"] = *p.Price
		}
		var row struct{ Variants []struct{ ID string } }
		owner.call("POST", t("/products"), body, &row)
		if len(row.Variants) == 0 {
			fail("product %s returned no variant", p.SKU)
		}
		variants[i] = row.Variants[0].ID
	}
	res.Products = len(variants)
	step("%d customers, %d products (priced, free gift, unpriced)", len(customerIDs), len(variants))

	for _, d := range b.Docs {
		owner.call("POST", t("/knowledge-documents"), map[string]string{"title": d.Title, "body": d.Body}, nil)
	}
	for _, s := range b.Scripts {
		var row struct {
			ID       string
			Version  int64
			Versions []struct{ ID string }
		}
		owner.call("POST", t("/scripts"), map[string]any{"name": s.Name, "triggers": s.Triggers, "answer": s.Answer}, &row)
		if len(row.Versions) == 0 {
			fail("script %q returned no version", s.Name)
		}
		owner.call("POST", t("/scripts/"+row.ID+"/activate"), map[string]any{"version_id": row.Versions[0].ID, "expected_version": row.Version}, nil)
	}
	step("%d knowledge documents, %d active scripts", len(b.Docs), len(b.Scripts))

	steps := make([]map[string]string, len(b.Steps))
	for i, s := range b.Steps {
		steps[i] = map[string]string{"name": s.Name, "handoff_mode": s.Mode}
	}
	var def struct {
		ID       string
		Versions []struct {
			ID     string
			Number int64
		}
	}
	owner.call("POST", t("/workflow-definitions"), map[string]any{"name": b.Workflow, "expected_version": 0, "steps": steps}, &def)
	if len(def.Versions) == 0 {
		fail("workflow %q returned no version", b.Workflow)
	}
	sort.Slice(def.Versions, func(i, j int) bool { return def.Versions[i].Number > def.Versions[j].Number })
	res.Workflow = def.Versions[0].ID
	step("workflow %q (acceptance, direct)", b.Workflow)

	// Orders are drafted by the first staff member as the assigned sale: only the assigned sale may confirm.
	sale := staff[0]
	line := func(i, qty int, unit *string) map[string]any {
		m := map[string]any{"variant_id": variants[i], "quantity": qty}
		if unit != nil {
			m["unit_price"] = *unit
		}
		return m
	}
	draft := func(customer *string, notes string, items ...map[string]any) (id string, version int64) {
		body := map[string]any{"version": 0, "employee_id": sale.UserID, "notes": notes, "items": items}
		if customer != nil {
			body["customer_id"] = *customer
		}
		var row struct {
			ID      string
			Version int64
		}
		sale.call("POST", t("/orders"), body, &row)
		return row.ID, row.Version
	}
	pricedUnit := b.Products[b.Priced].Price

	// 1. Confirmed order with a free gift line, then a work item on the workflow.
	confirmed, v := draft(&customerIDs[0], "Đơn mẫu đã xác nhận.", line(b.Priced, 2, pricedUnit), line(b.Gift, 1, price("0")))
	sale.call("POST", t("/orders/"+confirmed+"/confirm"), map[string]any{"version": v}, nil)
	var work struct{ ID string }
	owner.call("POST", t("/work-items"), map[string]string{"order_id": confirmed, "workflow_version_id": res.Workflow, "responsible_id": sale.UserID}, &work)
	res.WorkItem = work.ID

	// 2. Draft ready to confirm (customer with contact, every line explicitly priced).
	ready, _ := draft(&customerIDs[1], "Nháp đủ thông tin, chờ nhân viên xác nhận.", line(b.Priced, 1, pricedUnit))

	// 3. Incomplete draft: no customer yet and an unpriced line, so confirmation is refused.
	incomplete, _ := draft(nil, "Nháp thiếu thông tin: chưa chọn khách, chưa báo giá.", line(b.Unpriced, 1, nil))
	res.Orders = []string{confirmed, ready, incomplete}
	step("orders: confirmed %s (work %s), ready %s, incomplete %s", confirmed, work.ID, ready, incomplete)
	return res
}

// register creates a fresh account and keeps its access token in memory only.
func register(email, password, role string) *account {
	a := &account{Email: email, Role: role}
	var out struct {
		AccessToken string `json:"access_token"`
		UserID      string `json:"user_id"`
	}
	a.call("POST", "/auth/register", map[string]string{"email": email, "password": password}, &out)
	a.token, a.UserID = out.AccessToken, out.UserID
	return a
}

// call sends one JSON request with a fresh Idempotency-Key on writes and decodes the envelope's data into out.
// Any non-2xx status stops the run; the response body is printed because it carries no secrets on these routes.
func (a *account) call(method, path string, body, out any) {
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, apiURL+"/api/v1"+path, reader)
	if err != nil {
		fail("%s %s: %v", method, path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	if method != http.MethodGet {
		req.Header.Set("Idempotency-Key", uuid())
	}
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	res, err := client.Do(req)
	if err != nil {
		fail("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode/100 != 2 {
		fail("%s %s as %s: status %d: %s", method, path, a.Email, res.StatusCode, raw)
	}
	if out == nil {
		return
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || json.Unmarshal(env.Data, out) != nil {
		fail("%s %s: unexpected response: %s", method, path, raw)
	}
}

func uuid() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		fail("random: %v", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		fail("random: %v", err)
	}
	return hex.EncodeToString(b)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "seed: "+format+"\n", args...)
	os.Exit(1)
}

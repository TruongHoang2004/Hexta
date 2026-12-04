package mockplatform

import (
	"net/http"
	"testing"
	"time"
)

func TestBulkSendDeliversSignedWebhooksAndReportsProgress(t *testing.T) {
	mock, stub := setup(t, false)
	req := map[string]any{"platform": "facebook", "account_id": PageID(1), "count": 12, "rate": 200, "customers": 3, "texts": []string{"Alo"}}
	if status := call(t, "POST", mock.URL+"/mock/bulk", "", req, nil); status != http.StatusConflict {
		t.Fatalf("unsubscribed page must be refused: %d", status)
	}
	connectPage(t, mock.URL)
	var job bulkView
	if status := call(t, "POST", mock.URL+"/mock/bulk", "", req, &job); status != http.StatusAccepted || job.ID == "" {
		t.Fatalf("start: %d %+v", status, job)
	}
	var list struct{ Jobs []bulkView }
	deadline := time.Now().Add(5 * time.Second)
	for {
		call(t, "GET", mock.URL+"/mock/bulk", "", nil, &list)
		if len(list.Jobs) == 1 && list.Jobs[0].State != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not finish: %+v", list.Jobs)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if j := list.Jobs[0]; j.State != "done" || j.Sent != 12 || j.Accepted != 12 || j.Failed != 0 {
		t.Fatalf("job: %+v", j)
	}
	got := stub.deliveries()
	if len(got) != 12 || got[0].headers.Get("X-Hub-Signature-256") != SignFacebook(testSecret, got[0].body) {
		t.Fatalf("deliveries: %d", len(got))
	}
}

func TestBulkRejectsInvalidAndCancels(t *testing.T) {
	mock, _ := setup(t, false)
	connectPage(t, mock.URL)
	for _, bad := range []map[string]any{
		{"platform": "sms", "account_id": PageID(1), "count": 1},
		{"platform": "facebook", "account_id": PageID(1), "count": 0},
		{"platform": "facebook", "account_id": PageID(1), "count": maxBulkCount + 1},
		{"platform": "facebook", "account_id": PageID(1), "count": 5, "rate": maxBulkRate + 1},
	} {
		if status := call(t, "POST", mock.URL+"/mock/bulk", "", bad, nil); status != http.StatusBadRequest {
			t.Fatalf("%v: %d", bad, status)
		}
	}
	var job bulkView
	call(t, "POST", mock.URL+"/mock/bulk", "", map[string]any{"platform": "facebook", "account_id": PageID(1), "count": 1000, "rate": 1}, &job)
	call(t, "POST", mock.URL+"/mock/bulk/"+job.ID+"/cancel", "", nil, nil)
	var list struct{ Jobs []bulkView }
	deadline := time.Now().Add(5 * time.Second)
	for {
		call(t, "GET", mock.URL+"/mock/bulk", "", nil, &list)
		if list.Jobs[0].State == "cancelled" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("job not cancelled: %+v", list.Jobs[0])
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestTenantsWithoutDatabaseListMockAccounts(t *testing.T) {
	mock, _ := setup(t, false)
	connectPage(t, mock.URL)
	var out struct {
		Source  string
		Tenants []TenantInfo
	}
	if status := call(t, "GET", mock.URL+"/mock/tenants", "", nil, &out); status != 200 || out.Source != "mock" || len(out.Tenants) != 1 || len(out.Tenants[0].Accounts) < 2 {
		t.Fatalf("tenants: %d %+v", status, out)
	}
}

func TestBulkHistoryKeepsRunningJobs(t *testing.T) {
	mock, _ := setup(t, false)
	connectPage(t, mock.URL)
	var slow bulkView
	call(t, "POST", mock.URL+"/mock/bulk", "", map[string]any{"platform": "facebook", "account_id": PageID(1), "count": 1000, "rate": 1}, &slow)
	for i := 0; i < maxKeptJobs+5; i++ {
		var quick bulkView
		call(t, "POST", mock.URL+"/mock/bulk", "", map[string]any{"platform": "facebook", "account_id": PageID(1), "count": 1, "rate": 100}, &quick)
		call(t, "POST", mock.URL+"/mock/bulk/"+quick.ID+"/cancel", "", nil, nil)
		deadline := time.Now().Add(5 * time.Second)
		for {
			var list struct{ Jobs []bulkView }
			call(t, "GET", mock.URL+"/mock/bulk", "", nil, &list)
			if list.Jobs[0].State != "running" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("quick job did not finish")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	var list struct{ Jobs []bulkView }
	call(t, "GET", mock.URL+"/mock/bulk", "", nil, &list)
	if len(list.Jobs) != maxKeptJobs || list.Jobs[len(list.Jobs)-1].ID != slow.ID {
		t.Fatalf("running job must stay listed: %d jobs, oldest %s", len(list.Jobs), list.Jobs[len(list.Jobs)-1].ID)
	}
	if status := call(t, "POST", mock.URL+"/mock/bulk/"+slow.ID+"/cancel", "", nil, nil); status != http.StatusOK {
		t.Fatalf("cancel running job: %d", status)
	}
}

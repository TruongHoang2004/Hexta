package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/common"
	applog "github.com/TruongHoang2004/Hexta/services/api/common/log"
	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
)

// TestQuickRepliesHTTPContract covers the quick reply HTTP contract: 201 on create, 200 on update and list, 204 on
// delete, 400 for malformed input, 403 for member writes and 409 for stale versions and duplicate titles.
func TestQuickRepliesHTTPContract(t *testing.T) {
	previous := config.AppConfig
	if config.AppConfig == nil {
		config.AppConfig = &config.Config{}
	}
	applog.GetLogger()
	t.Cleanup(func() { config.AppConfig = previous })
	db := testutil.Database(t)
	tenant, owner, member := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, row := range []any{&model.Tenant{ID: tenant, Name: "HTTP", Slug: tenant, OwnerID: owner, Status: model.TenantStatusActive}, &model.TenantMember{TenantID: tenant, UserID: owner, Role: model.RoleOwner}, &model.TenantMember{TenantID: tenant, UserID: member}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctrl := NewQuickReplyController(validator.New(), service.NewQuickReplyService(repository.NewQuickReplyRepository(db)))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(common.SetAuthInfo(c.Request.Context(), &types.AuthInfo{UserID: c.GetHeader("Test-Actor")}))
	})
	g := router.Group("/tenants/:tenantID")
	g.GET("/quick-replies", ctrl.ListQuickReplies)
	g.POST("/quick-replies", ctrl.CreateQuickReply)
	g.PUT("/quick-replies/:id", ctrl.UpdateQuickReply)
	g.DELETE("/quick-replies/:id", ctrl.DeleteQuickReply)
	call := func(method, path, actor, body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/tenants/"+tenant+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Test-Actor", actor)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s got %d, want %d: %s", method, path, res.Code, status, res.Body.String())
		}
		return res.Body.Bytes()
	}
	decode := func(body []byte, into any) {
		t.Helper()
		if err := json.Unmarshal(body, &struct {
			Data any `json:"data"`
		}{Data: into}); err != nil {
			t.Fatal(err)
		}
	}

	if body := call(http.MethodGet, "/quick-replies", member, "", http.StatusOK); !strings.Contains(string(body), `"items":[]`) {
		t.Fatalf("an empty list is an empty array: %s", body)
	}
	call(http.MethodPost, "/quick-replies", owner, `{"title":"","body":"x"}`, http.StatusBadRequest)
	call(http.MethodPost, "/quick-replies", owner, `{"title":"   ","body":"x"}`, http.StatusBadRequest)
	call(http.MethodPost, "/quick-replies", owner, `{"title":"x"`, http.StatusBadRequest)
	call(http.MethodPost, "/quick-replies", owner, fmt.Sprintf(`{"title":"x","body":"%s"}`, strings.Repeat("ữ", types.QuickReplyMaxBody+1)), http.StatusBadRequest)
	call(http.MethodPost, "/quick-replies", member, `{"title":"Chào","body":"Xin chào"}`, http.StatusForbidden)

	var created dto.QuickReply
	decode(call(http.MethodPost, "/quick-replies", owner, `{"title":" Chào khách ","body":"Dạ em chào anh/chị ạ."}`, http.StatusCreated), &created)
	if created.ID == "" || created.Title != "Chào khách" || created.Version != 1 || created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("created: %+v", created)
	}
	call(http.MethodPost, "/quick-replies", owner, `{"title":"CHÀO KHÁCH","body":"x"}`, http.StatusConflict)

	path := "/quick-replies/" + created.ID
	call(http.MethodPut, "/quick-replies/not-a-uuid", owner, `{"title":"x","body":"y","expected_version":1}`, http.StatusBadRequest)
	call(http.MethodPut, path, owner, `{"title":"x","body":"y","expected_version":0}`, http.StatusBadRequest)
	call(http.MethodPut, path, member, `{"title":"x","body":"y","expected_version":1}`, http.StatusForbidden)
	call(http.MethodPut, "/quick-replies/"+uuid.NewString(), owner, `{"title":"x","body":"y","expected_version":1}`, http.StatusNotFound)
	var updated dto.QuickReply
	decode(call(http.MethodPut, path, owner, `{"title":"Chào khách","body":"Dạ em chào ạ.","expected_version":1}`, http.StatusOK), &updated)
	if updated.Version != 2 || updated.Body != "Dạ em chào ạ." {
		t.Fatalf("updated: %+v", updated)
	}
	call(http.MethodPut, path, owner, `{"title":"x","body":"y","expected_version":1}`, http.StatusConflict)

	var list dto.QuickRepliesResponse
	decode(call(http.MethodGet, "/quick-replies", member, "", http.StatusOK), &list)
	if len(list.Items) != 1 || list.Items[0].ID != created.ID || list.Items[0].Version != 2 {
		t.Fatalf("list: %+v", list)
	}

	call(http.MethodDelete, path, owner, "", http.StatusBadRequest)
	call(http.MethodDelete, path+"?expected_version=abc", owner, "", http.StatusBadRequest)
	call(http.MethodDelete, path+"?expected_version=1", owner, "", http.StatusConflict)
	call(http.MethodDelete, path+"?expected_version=2", member, "", http.StatusForbidden)
	if body := call(http.MethodDelete, path+"?expected_version=2", owner, "", http.StatusNoContent); len(body) != 0 {
		t.Fatalf("204 carries no body: %s", body)
	}
	call(http.MethodDelete, path+"?expected_version=2", owner, "", http.StatusNotFound)
}

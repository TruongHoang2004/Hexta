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
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
)

// TestAIInstructionsHTTPContract covers the AI instructions HTTP contract: the empty default with a null updated_at,
// 400 for malformed or invalid input, 403 for member writes and 409 for stale versions.
func TestAIInstructionsHTTPContract(t *testing.T) {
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
	ctrl := NewAIInstructionsController(validator.New(), service.NewAIInstructionsService(repository.NewAIInstructionsRepository(db)))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(common.SetAuthInfo(c.Request.Context(), &types.AuthInfo{UserID: c.GetHeader("Test-Actor")}))
	})
	g := router.Group("/tenants/:tenantID")
	g.GET("/settings/ai-instructions", ctrl.GetAIInstructions)
	g.PUT("/settings/ai-instructions", ctrl.UpdateAIInstructions)
	call := func(method, actor, body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/tenants/"+tenant+"/settings/ai-instructions", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Test-Actor", actor)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s got %d, want %d: %s", method, res.Code, status, res.Body.String())
		}
		return res.Body.Bytes()
	}
	type payload struct {
		Instructions string  `json:"instructions"`
		Version      int64   `json:"version"`
		UpdatedAt    *string `json:"updated_at"`
	}
	decode := func(body []byte) payload {
		t.Helper()
		var envelope struct {
			Data payload `json:"data"`
		}
		if err := json.Unmarshal(body, &envelope); err != nil {
			t.Fatal(err)
		}
		return envelope.Data
	}

	if body := call(http.MethodGet, member, "", http.StatusOK); !strings.Contains(string(body), `"updated_at":null`) || decode(body).Version != 0 {
		t.Fatalf("the default is empty at version 0 with a null updated_at: %s", body)
	}
	call(http.MethodPut, owner, `{"expected_version":0}`, http.StatusBadRequest)
	call(http.MethodPut, owner, `{"instructions":"x"`, http.StatusBadRequest)
	call(http.MethodPut, owner, `{"instructions":"x","expected_version":-1}`, http.StatusBadRequest)
	call(http.MethodPut, owner, `{"instructions":"Chào {ten_khach}","expected_version":0}`, http.StatusBadRequest)
	call(http.MethodPut, owner, `{"instructions":"a\u0007b","expected_version":0}`, http.StatusBadRequest)
	call(http.MethodPut, owner, fmt.Sprintf(`{"instructions":"%s","expected_version":0}`, strings.Repeat("ữ", types.AIInstructionsMaxRunes+1)), http.StatusBadRequest)
	call(http.MethodPut, member, `{"instructions":"Xưng em","expected_version":0}`, http.StatusForbidden)

	saved := decode(call(http.MethodPut, owner, `{"instructions":"  Xưng em\n\tGọi khách là anh/chị  ","expected_version":0}`, http.StatusOK))
	if saved.Instructions != "Xưng em\n\tGọi khách là anh/chị" || saved.Version != 1 || saved.UpdatedAt == nil {
		t.Fatalf("save: %+v", saved)
	}
	call(http.MethodPut, owner, `{"instructions":"x","expected_version":0}`, http.StatusConflict)
	if read := decode(call(http.MethodGet, member, "", http.StatusOK)); read.Instructions != saved.Instructions || read.Version != 1 {
		t.Fatalf("members read the saved instructions: %+v", read)
	}
	if cleared := decode(call(http.MethodPut, owner, `{"instructions":"","expected_version":1}`, http.StatusOK)); cleared.Instructions != "" || cleared.Version != 2 {
		t.Fatalf("an empty string clears: %+v", cleared)
	}
}

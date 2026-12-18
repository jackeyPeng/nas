package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"nas-panel/common"
)

func TestModulesAPIRequiresAuthentication(t *testing.T) {
	common.InitAuth("test-secret-modules-api")
	reg := buildModuleRegistry()
	req := httptest.NewRequest(http.MethodGet, "/api/modules", nil)
	rec := httptest.NewRecorder()
	common.AuthMiddleware(handleModulesAPI(reg))(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/modules without token = %d, want 401", rec.Code)
	}
}

func TestModulesAPIReturnsRegisteredModuleMetadata(t *testing.T) {
	common.InitAuth("test-secret-modules-api")
	token, err := common.CreateToken("tester")
	if err != nil {
		t.Fatalf("CreateToken() error = %v", err)
	}

	reg := buildModuleRegistry()
	req := httptest.NewRequest(http.MethodGet, "/api/modules", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	common.AuthMiddleware(handleModulesAPI(reg))(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/modules = %d, want 200", rec.Code)
	}

	var got struct {
		Edition string              `json:"edition"`
		Modules []common.ModuleInfo `json:"modules"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode /api/modules response: %v", err)
	}
	if got.Edition != string(common.CurrentEdition()) {
		t.Errorf("edition = %q, want %q", got.Edition, common.CurrentEdition())
	}
	foundHealth, foundVault := false, false
	for _, module := range got.Modules {
		switch module.Name {
		case "health":
			foundHealth = true
			if module.LabelKey != "nav.health" || module.Group != "overview" {
				t.Errorf("health metadata = %+v, want nav.health/overview", module)
			}
		case "vault":
			foundVault = true
			if module.LabelKey != "nav.vault" || module.Group != "toolbox" {
				t.Errorf("vault metadata = %+v, want nav.vault/toolbox", module)
			}
		}
	}
	if !foundHealth || !foundVault {
		t.Errorf("modules contain health=%v, vault=%v; got %+v", foundHealth, foundVault, got.Modules)
	}
}

func TestModulesAPIMethodNotAllowed(t *testing.T) {
	reg := buildModuleRegistry()
	req := httptest.NewRequest(http.MethodPost, "/api/modules", nil)
	rec := httptest.NewRecorder()
	handleModulesAPI(reg)(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/modules = %d, want 405", rec.Code)
	}
}

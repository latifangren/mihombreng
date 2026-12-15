package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mihombreng/pkg/config"

	"github.com/gin-gonic/gin"
)

type mockService struct{ cfg *config.MihomoConfig }

func (m *mockService) Start() error                                          { return nil }
func (m *mockService) Stop(bool) error                                       { return nil }
func (m *mockService) Restart() error                                        { return nil }
func (m *mockService) RestartWithPreviousRouting(config.RoutingConfig) error { return nil }
func (m *mockService) RestoreState() error                                   { return nil }
func (m *mockService) GetAppConfig() *config.MihomoConfig                    { return m.cfg }
func (m *mockService) UpdateAppConfig(*config.MihomoConfig) error            { return nil }
func (m *mockService) GetStatus() string                                     { return "stopped" }
func (m *mockService) GetUptime() int64                                      { return 0 }
func (m *mockService) GetLogs(int) ([]string, error)                         { return nil, nil }
func (m *mockService) ClearLogs() error                                      { return nil }
func (m *mockService) ValidateRouting(config.RoutingConfig) (bool, []string) { return true, nil }
func (m *mockService) GetRoutingHealth() (bool, string, int64)               { return true, "", 0 }
func (m *mockService) GetDetailedHealth() map[string]interface{}             { return nil }

func testHandler(t *testing.T) (*AppHandler, *config.Config, string, string) {
	t.Helper()
	dir := t.TempDir()
	corePath := filepath.Join(dir, "mihomo")
	if err := os.WriteFile(corePath, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Version: "1.0.0",
		Mihomo: config.MihomoConfig{
			CorePath:   corePath,
			ConfigPath: filepath.Join(dir, "configs", "config.yaml"),
			WorkingDir: dir,
			APISecret:  "core-secret-value",
		},
		API: config.APIConfig{RateLimit: 100, AuthToken: "app-credential-value"},
		Backup: config.BackupConfig{Targets: []config.RemoteBackupTarget{
			{Name: "dav", Type: "webdav", URL: "https://dav.example.com", Username: "u", Password: "dav-password-value", Enabled: true},
		}},
	}
	configPath := filepath.Join(dir, "mihombreng.yaml")
	h := NewAppHandler(cfg, &mockService{cfg: &cfg.Mihomo}, configPath)
	return h, cfg, configPath, corePath
}

func TestGetConfigMasksSecrets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, _, _, _ := testHandler(t)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/app/config", nil)
	h.GetConfig(c)
	body := w.Body.String()
	for _, secret := range []string{"core-secret-value", "app-credential-value", "dav-password-value"} {
		if strings.Contains(body, secret) {
			t.Fatalf("secret %q leaked in GET config: %s", secret, body)
		}
	}
	if !strings.Contains(body, config.MaskedSecret) {
		t.Fatalf("mask missing in GET config: %s", body)
	}
}

func TestUpdateConfigMaskRoundTripKeepsSecrets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, cfg, _, corePath := testHandler(t)
	payload := map[string]any{
		"mihomo": map[string]any{
			"core_path":   corePath,
			"config_path": cfg.Mihomo.ConfigPath,
			"working_dir": cfg.Mihomo.WorkingDir,
			"api_secret":  config.MaskedSecret,
		},
		"api": map[string]any{
			"rate_limit": 100,
			"auth_token": config.MaskedSecret,
		},
		"backup": map[string]any{
			"targets": []map[string]any{
				{"name": "dav", "type": "webdav", "url": "https://dav.example.com", "username": "u", "password": config.MaskedSecret, "enabled": true},
			},
		},
	}
	data, _ := json.Marshal(payload)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/v1/app/config", bytes.NewReader(data))
	c.Request.Header.Set("Content-Type", "application/json")
	h.UpdateConfig(c)
	if w.Code != http.StatusOK {
		t.Fatalf("update failed: %d %s", w.Code, w.Body.String())
	}
	if cfg.API.AuthToken != "app-credential-value" {
		t.Errorf("auth credential overwritten by mask: %q", cfg.API.AuthToken)
	}
	if cfg.Mihomo.APISecret != "core-secret-value" {
		t.Errorf("api secret overwritten by mask: %q", cfg.Mihomo.APISecret)
	}
	if cfg.Backup.Targets[0].Password != "dav-password-value" {
		t.Errorf("webdav password overwritten by mask: %q", cfg.Backup.Targets[0].Password)
	}
}

func TestUpdateConfigRejectsBadCorePath(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, cfg, _, _ := testHandler(t)
	for _, corePath := range []string{"relative/mihomo", "/nonexistent/mihomo", cfg.Mihomo.WorkingDir} {
		payload := map[string]any{
			"mihomo": map[string]any{
				"core_path":   corePath,
				"config_path": cfg.Mihomo.ConfigPath,
				"working_dir": cfg.Mihomo.WorkingDir,
			},
		}
		data, _ := json.Marshal(payload)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPut, "/api/v1/app/config", bytes.NewReader(data))
		c.Request.Header.Set("Content-Type", "application/json")
		h.UpdateConfig(c)
		if w.Code != http.StatusBadRequest {
			t.Errorf("core_path %q accepted: %d %s", corePath, w.Code, w.Body.String())
		}
	}
	// Relative working_dir / config_path rejected too.
	payload := map[string]any{
		"mihomo": map[string]any{
			"core_path":   cfg.Mihomo.CorePath,
			"config_path": "relative.yaml",
			"working_dir": cfg.Mihomo.WorkingDir,
		},
	}
	data, _ := json.Marshal(payload)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/v1/app/config", bytes.NewReader(data))
	c.Request.Header.Set("Content-Type", "application/json")
	h.UpdateConfig(c)
	if w.Code != http.StatusBadRequest {
		t.Errorf("relative config_path accepted: %d", w.Code)
	}
}

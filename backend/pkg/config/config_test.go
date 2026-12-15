package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadCreatesRandomTokenAnd0600(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "mihombreng.yaml")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.API.AuthToken) < 32 {
		t.Fatalf("generated credential too short: %d chars", len(cfg.API.AuthToken))
	}
	if cfg.API.EnableSwagger {
		t.Error("swagger must default to off")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("config mode = %o, want 600", info.Mode().Perm())
	}
	// Reload keeps the same credential.
	cfg2, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.API.AuthToken != cfg.API.AuthToken {
		t.Error("credential changed across reload")
	}
}

func TestLoadGeneratesTokenForExistingEmptyConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mihombreng.yaml")
	if err := os.WriteFile(path, []byte("version: \"1.0.0\"\napi:\n  rate_limit: 100\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.API.AuthToken == "" {
		t.Fatal("empty credential was not replaced")
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Errorf("config mode = %o, want 600", info.Mode().Perm())
	}
	data, _ := os.ReadFile(path)
	if len(data) == 0 {
		t.Fatal("config not saved back")
	}
}

func TestSaveTightensExistingFileMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mihombreng.yaml")
	if err := os.WriteFile(path, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Errorf("config mode = %o, want 600", info.Mode().Perm())
	}
}

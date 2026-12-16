package subscription

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestBuildProviderYAMLInjection(t *testing.T) {
	evil := "https://example.com/sub\nevil-key: pwned\npath: /etc/cron.d/x"
	content, err := buildProviderYAML(Subscription{
		URL:              evil,
		ProviderFilename: "sub.yaml",
		UpdateInterval:   3600,
	})
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal(content, &parsed); err != nil {
		t.Fatalf("generated YAML does not parse: %v\n%s", err, content)
	}
	if _, ok := parsed["evil-key"]; ok {
		t.Fatalf("YAML injection succeeded:\n%s", content)
	}
	if parsed["url"] != evil {
		t.Fatalf("url round-trip mismatch: %q", parsed["url"])
	}
	if parsed["path"] != "./proxy_providers/sub.yaml" {
		t.Fatalf("path overwritten by injection: %q", parsed["path"])
	}
}

func TestWriteProviderFileMode0600(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(dir)
	item := Subscription{URL: "https://example.com/sub", ProviderFilename: "a.yaml", UpdateInterval: 60}
	if err := svc.writeProviderFile(item); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "proxy_providers", "a.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("provider file mode = %o, want 600", info.Mode().Perm())
	}
	// Traversal filename must be rejected by safeJoin.
	item.ProviderFilename = "../evil.yaml"
	if err := svc.writeProviderFile(item); err == nil {
		t.Error("traversal provider filename accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "evil.yaml")); !os.IsNotExist(err) {
		t.Error("file written outside provider dir")
	}
}

func TestValidateRejectsPrivateURL(t *testing.T) {
	svc := NewService(t.TempDir())
	item := Subscription{Name: "x", URL: "http://192.168.1.1/sub", ProviderFilename: "x.yaml"}
	if err := svc.validate(item, nil, ""); err == nil {
		t.Fatal("private subscription URL accepted")
	}
	if !strings.Contains(item.URL, "192.168") {
		t.Fatal("fixture broken")
	}
}

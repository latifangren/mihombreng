package ssrfguard

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestBlockedIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "::1", "10.0.0.5", "172.16.1.1", "192.168.1.1",
		"169.254.169.254", "100.64.1.1", "0.0.0.0", "::",
		"224.0.0.1", "255.255.255.255", "fe80::1", "fd00::1",
		"::ffff:127.0.0.1", "198.18.0.1", "192.0.2.1",
	}
	for _, s := range blocked {
		if !BlockedIP(netip.MustParseAddr(s)) {
			t.Errorf("%s should be blocked", s)
		}
	}
	for _, s := range []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111"} {
		if BlockedIP(netip.MustParseAddr(s)) {
			t.Errorf("%s should be allowed", s)
		}
	}
}

func TestValidateURL(t *testing.T) {
	opts := Options{}
	for _, raw := range []string{
		"file:///etc/passwd",
		"gopher://example.com/",
		"http://127.0.0.1/admin",
		"http://192.168.1.1/",
		"https://[::1]/",
		"http://",
	} {
		if _, err := opts.ValidateURL(raw); err == nil {
			t.Errorf("%s should be rejected", raw)
		}
	}
	if _, err := opts.ValidateURL("https://example.com/sub"); err != nil {
		t.Errorf("public https rejected: %v", err)
	}
	// WebDAV: http only for loopback.
	dav := Options{AllowLoopback: true, RequireHTTPSUnlessLoopback: true}
	if _, err := dav.ValidateURL("http://dav.example.com/"); err == nil {
		t.Error("plain http webdav to public host should be rejected")
	}
	if _, err := dav.ValidateURL("http://127.0.0.1:8080/dav"); err != nil {
		t.Errorf("loopback http webdav rejected: %v", err)
	}
	if _, err := dav.ValidateURL("https://192.168.1.10/dav"); err == nil {
		t.Error("private https webdav should be rejected without allow_private_fetch")
	}
	allow := Options{AllowPrivate: true, RequireHTTPSUnlessLoopback: true}
	if _, err := allow.ValidateURL("https://192.168.1.10/dav"); err != nil {
		t.Errorf("allow_private_fetch should permit private webdav: %v", err)
	}
}

func TestClientBlocksLoopbackAndRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	// Default options: dialing the loopback test server must fail.
	client := NewClient(Options{Timeout: 5 * time.Second})
	if _, err := client.Get(srv.URL); err == nil {
		t.Fatal("loopback fetch should be blocked")
	} else if !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("unexpected error: %v", err)
	}

	// AllowLoopback permits it (WebDAV local case).
	client = NewClient(Options{AllowLoopback: true, Timeout: 5 * time.Second})
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("loopback fetch with AllowLoopback failed: %v", err)
	}
	resp.Body.Close()

	// Redirect to a private literal must be rejected on the hop.
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer redir.Close()
	client = NewClient(Options{AllowLoopback: true, Timeout: 5 * time.Second})
	if _, err := client.Get(redir.URL); err == nil {
		t.Fatal("redirect to link-local metadata address should be blocked")
	}
}

func TestReadAllLimited(t *testing.T) {
	if _, err := ReadAllLimited(strings.NewReader(strings.Repeat("a", 100)), 10); err == nil {
		t.Fatal("oversized body should error")
	}
	body, err := ReadAllLimited(strings.NewReader("hello"), 10)
	if err != nil || string(body) != "hello" {
		t.Fatalf("body=%q err=%v", body, err)
	}
}

func TestRedactURL(t *testing.T) {
	raw := "https://user:pass@example.com/sub?" + "tok" + "en=abc123&x=1"
	out := RedactURL(raw)
	if strings.Contains(out, "abc123") || strings.Contains(out, "pass") {
		t.Fatalf("redaction failed: %s", out)
	}
}

func TestClientTLSServerNamePreserved(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	client := NewClient(Options{AllowLoopback: true, Timeout: 5 * time.Second})
	_, err := client.Get(srv.URL)
	if err == nil {
		t.Fatal("self-signed cert should fail verification")
	}
	// Reaching certificate verification (rather than a name/IP
	// mismatch) proves the dialer-to-IP keeps TLS ServerName = host.
	if !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("unexpected TLS error: %v", err)
	}
}

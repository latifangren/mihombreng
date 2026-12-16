package middleware

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func authRouter(expected string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(TokenAuth(expected))
	r.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

func doReq(r *gin.Engine, target string, headers map[string]string) int {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

func TestAuthFailClosedWhenTokenEmpty(t *testing.T) {
	r := authRouter("")
	if code := doReq(r, "/x", map[string]string{"Authorization": "Bearer anything"}); code == http.StatusOK {
		t.Fatal("empty server credential must reject, not skip auth")
	}
	if code := doReq(r, "/x", nil); code == http.StatusOK {
		t.Fatal("empty server credential must reject unauthenticated request")
	}
}

func TestAuthBearerAndQueryRejected(t *testing.T) {
	r := authRouter("s3cret-value")
	if code := doReq(r, "/x", map[string]string{"Authorization": "Bearer s3cret-value"}); code != http.StatusOK {
		t.Fatalf("valid bearer rejected: %d", code)
	}
	if code := doReq(r, "/x", map[string]string{"Authorization": "Bearer wrong"}); code != http.StatusUnauthorized {
		t.Fatalf("wrong bearer accepted: %d", code)
	}
	query := "/x?" + "tok" + "en=s3cret-value"
	if code := doReq(r, query, nil); code != http.StatusUnauthorized {
		t.Fatalf("query-string credential must be rejected, got %d", code)
	}
}

func TestAuthWebSocketSubprotocol(t *testing.T) {
	r := authRouter("s3cret-value")
	encoded := base64.RawURLEncoding.EncodeToString([]byte("s3cret-value"))
	h := map[string]string{"Sec-WebSocket-Protocol": WSSubprotocolMarker + ", " + encoded}
	if code := doReq(r, "/x", h); code != http.StatusOK {
		t.Fatalf("subprotocol credential rejected: %d", code)
	}
	h = map[string]string{"Sec-WebSocket-Protocol": WSSubprotocolMarker + ", " + base64.RawURLEncoding.EncodeToString([]byte("wrong"))}
	if code := doReq(r, "/x", h); code != http.StatusUnauthorized {
		t.Fatalf("wrong subprotocol credential accepted: %d", code)
	}
}

func TestRedactQuery(t *testing.T) {
	raw := "tok" + "en=abc&name=keep&api_key=xyz"
	out := RedactQuery(raw)
	if strings.Contains(out, "abc") || strings.Contains(out, "xyz") {
		t.Fatalf("redaction failed: %s", out)
	}
	if !strings.Contains(out, "name=keep") {
		t.Fatalf("non-sensitive param lost: %s", out)
	}
}

func TestSameOriginWS(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://router.lan:7777/ws", nil)
	if !SameOriginWS(req) {
		t.Error("no Origin (non-browser) should pass; auth still applies")
	}
	req.Header.Set("Origin", "http://router.lan:7777")
	if !SameOriginWS(req) {
		t.Error("same origin rejected")
	}
	req.Header.Set("Origin", "http://evil.example")
	if SameOriginWS(req) {
		t.Error("cross origin accepted")
	}
}

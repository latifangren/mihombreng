package middleware

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	// DefaultMaxBodyBytes caps JSON/form request bodies.
	DefaultMaxBodyBytes = 10 << 20 // 10 MiB
	// BackupRestoreMaxBodyBytes caps the backup-restore upload route.
	BackupRestoreMaxBodyBytes = 100 << 20 // 100 MiB
)

// MaxBodyBytes wraps the request body in http.MaxBytesReader. The
// backup-restore upload gets the larger, route-specific limit.
func MaxBodyBytes() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body != nil {
			limit := int64(DefaultMaxBodyBytes)
			if c.Request.Method == http.MethodPost && c.FullPath() == "/api/v1/backup/restore" {
				limit = BackupRestoreMaxBodyBytes
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		}
		c.Next()
	}
}

var sensitiveQueryKeys = []string{"token", "secret", "password", "api_key", "apikey", "auth", "key"}

// RedactQuery returns rawQuery with sensitive values replaced.
func RedactQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return "REDACTED"
	}
	for k := range values {
		lk := strings.ToLower(k)
		for _, s := range sensitiveQueryKeys {
			if strings.Contains(lk, s) {
				values.Set(k, "REDACTED")
				break
			}
		}
	}
	return values.Encode()
}

// RedactedLogger is gin's access logger with credential-bearing query
// parameters redacted, so a stray credential in a URL never lands in
// the log file.
func RedactedLogger() gin.HandlerFunc {
	return gin.LoggerWithFormatter(func(param gin.LogFormatterParams) string {
		path := param.Path
		if i := strings.IndexByte(path, '?'); i >= 0 {
			path = path[:i+1] + RedactQuery(path[i+1:])
		}
		return fmt.Sprintf("[GIN] %s | %3d | %13v | %15s | %-7s %s\n",
			param.TimeStamp.Format(time.RFC3339),
			param.StatusCode,
			param.Latency,
			param.ClientIP,
			param.Method,
			path,
		)
	})
}

// SameOriginWS is a websocket.Upgrader CheckOrigin that only allows
// browsers on the same origin. Requests without an Origin header
// (non-browser clients) pass; authentication still applies.
func SameOriginWS(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

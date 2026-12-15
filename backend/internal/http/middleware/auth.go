package middleware

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// WSSubprotocolMarker is offered by the web UI as the first WebSocket
// subprotocol; the second subprotocol carries base64url(auth credential).
// The server echoes only the marker, never the credential.
const WSSubprotocolMarker = "mihombreng-auth"

func constantTimeEqual(a, b string) bool {
	ha := sha256.Sum256([]byte(a))
	hb := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

// TokenAuth validates against a fixed credential. Prefer TokenAuthFunc
// so rotation via PUT /app/config takes effect without a restart.
func TokenAuth(expected string) gin.HandlerFunc {
	return TokenAuthFunc(func() string { return expected })
}

// TokenAuthFunc is fail-closed: an empty configured credential rejects
// every request instead of skipping authentication. Credentials are
// accepted only via the Authorization header or the WebSocket
// subprotocol, never via query string (logs / browser history).
func TokenAuthFunc(expected func() string) gin.HandlerFunc {
	return func(c *gin.Context) {
		want := expected()
		if want == "" {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"error": "unauthorized: server auth credential is not configured",
			})
			return
		}

		if authHeader := c.GetHeader("Authorization"); authHeader != "" {
			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) == 2 && strings.EqualFold(parts[0], "bearer") &&
				constantTimeEqual(strings.TrimSpace(parts[1]), want) {
				c.Next()
				return
			}
		}

		if secProtocol := c.GetHeader("Sec-WebSocket-Protocol"); secProtocol != "" {
			protos := strings.Split(secProtocol, ",")
			for i, p := range protos {
				p = strings.TrimSpace(p)
				if p == WSSubprotocolMarker && i+1 < len(protos) {
					encoded := strings.TrimSpace(protos[i+1])
					if decoded, err := base64.RawURLEncoding.DecodeString(encoded); err == nil &&
						constantTimeEqual(string(decoded), want) {
						c.Next()
						return
					}
				}
				// Legacy clients sent the raw credential as subprotocol.
				if constantTimeEqual(p, want) {
					c.Next()
					return
				}
			}
		}

		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
			"error": "unauthorized: missing or invalid credential",
		})
	}
}

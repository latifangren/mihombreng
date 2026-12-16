// Package ssrfguard builds HTTP clients for fetching user-supplied URLs
// (subscriptions, providers, WebDAV) without letting them reach
// non-public addresses. Validation happens at dial time against the
// resolved IPs and the connection is made to a validated IP directly,
// so DNS rebinding between check and connect cannot swap in a private
// address.
package ssrfguard

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// MaxFetchBytes caps subscription/provider/WebDAV response bodies.
const MaxFetchBytes = 10 << 20 // 10 MiB

type Options struct {
	// AllowPrivate permits private/loopback/link-local destinations.
	// Default false; only enable via explicit operator config
	// (api.allow_private_fetch).
	AllowPrivate bool
	// AllowLoopback permits loopback destinations even when AllowPrivate
	// is false (WebDAV over plain HTTP on the same host).
	AllowLoopback bool
	// RequireHTTPSUnlessLoopback rejects plain HTTP unless the host is
	// localhost / a loopback literal (WebDAV carries credentials).
	RequireHTTPSUnlessLoopback bool
	Timeout                    time.Duration
}

var extraBlocked = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),   // CGNAT (also in IsPrivate, kept explicit)
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF special registry
	netip.MustParsePrefix("192.0.2.0/24"),    // TEST-NET-1
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // TEST-NET-2
	netip.MustParsePrefix("203.0.113.0/24"),  // TEST-NET-3
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved (incl. broadcast)
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
	netip.MustParsePrefix("fec0::/10"),       // deprecated site-local
}

// BlockedIP reports whether ip is not a public unicast address.
func BlockedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsUnspecified() || ip.IsLoopback() ||
		ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() ||
		ip.IsInterfaceLocalMulticast() {
		return true
	}
	for _, p := range extraBlocked {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func (o Options) ipAllowed(ip netip.Addr) bool {
	ip = ip.Unmap()
	if o.AllowPrivate {
		// Even then, never dial unspecified/multicast.
		return ip.IsValid() && !ip.IsUnspecified() && !ip.IsMulticast() &&
			!ip.IsLinkLocalMulticast() && !ip.IsInterfaceLocalMulticast()
	}
	if o.AllowLoopback && ip.IsLoopback() {
		return true
	}
	return !BlockedIP(ip)
}

// ValidateURL checks scheme and host shape. IP-level checks happen in the
// dialer (see NewClient); this is the cheap pre-flight for config input.
func (o Options) ValidateURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("URL scheme %q not allowed (http/https only)", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("URL has no host")
	}
	if o.RequireHTTPSUnlessLoopback && u.Scheme == "http" && !o.AllowPrivate {
		if !isLoopbackHost(host) {
			return nil, fmt.Errorf("plain http is only allowed for loopback hosts; use https")
		}
	}
	// Literal IPs can be judged immediately.
	if ip, err := netip.ParseAddr(host); err == nil && !o.ipAllowed(ip) {
		return nil, fmt.Errorf("URL host %s is a non-public address", host)
	}
	return u, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

// dialContext resolves the host, rejects the connection if any resolved
// address is disallowed (mixed answers are a rebinding smell), then dials
// a validated IP directly.
func (o Options) dialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		for _, a := range addrs {
			if ip, ok := netipxFromIP(a.IP); ok {
				ips = append(ips, ip)
			}
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("ssrfguard: no addresses for host %q", host)
	}
	for _, ip := range ips {
		if !o.ipAllowed(ip) {
			return nil, fmt.Errorf("ssrfguard: host %q resolves to non-public address %s", host, ip)
		}
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	var lastErr error
	for _, ip := range ips {
		// Respect the requested network family.
		if network == "tcp4" && !ip.Is4() && !ip.Is4In6() {
			continue
		}
		if network == "tcp6" && ip.Is4() {
			continue
		}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("ssrfguard: no usable address for host %q", host)
	}
	return nil, lastErr
}

func netipxFromIP(ip net.IP) (netip.Addr, bool) {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

// NewClient returns an http.Client whose dialer enforces Options and
// whose redirects are re-validated (scheme downgrade / host shape; IPs
// are re-checked by the dialer on every hop).
func NewClient(o Options) *http.Client {
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	transport := &http.Transport{
		Proxy:                 nil, // never route guarded fetches through env proxies
		DialContext:           o.dialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("ssrfguard: too many redirects")
			}
			if _, err := o.ValidateURL(req.URL.String()); err != nil {
				return err
			}
			// No https -> http downgrade.
			if via[0].URL.Scheme == "https" && req.URL.Scheme == "http" && !o.AllowPrivate {
				if !(o.RequireHTTPSUnlessLoopback && isLoopbackHost(req.URL.Hostname())) {
					return fmt.Errorf("ssrfguard: redirect downgrades https to http")
				}
			}
			return nil
		},
	}
}

// ReadAllLimited reads at most limit bytes; exceeding it is an error
// rather than a silent truncation.
func ReadAllLimited(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("response body exceeds %d bytes", limit)
	}
	return body, nil
}

// RedactURL strips credentials and sensitive query values for logging.
func RedactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "<unparseable url>"
	}
	u.User = nil
	q := u.Query()
	for k := range q {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "token") || strings.Contains(lk, "secret") ||
			strings.Contains(lk, "password") || strings.Contains(lk, "key") ||
			strings.Contains(lk, "auth") {
			q.Set(k, "REDACTED")
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

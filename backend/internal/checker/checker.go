// Package checker runs one active check (HTTP, TCP or SSL) against a target.
package checker

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"pulsegate/internal/store"
)

// SSLWarnDays: a certificate expiring sooner than this fails the check.
const SSLWarnDays = 14

// Checker holds the shared HTTP client.
type Checker struct {
	client *http.Client
}

// New returns a checker. Redirects are followed (up to 5) like a browser would.
func New() *Checker {
	tr := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
		DisableKeepAlives:   true, // each check measures a fresh connection
	}
	return &Checker{client: &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}}
}

// Run performs the monitor's check and returns its result.
func (c *Checker) Run(ctx context.Context, m store.Monitor) store.CheckResult {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(m.TimeoutMs)*time.Millisecond)
	defer cancel()
	start := time.Now()
	var r store.CheckResult
	switch m.Type {
	case "tcp":
		r = c.tcp(ctx, m)
	case "ssl":
		r = c.ssl(ctx, m)
	default:
		r = c.http(ctx, m)
	}
	r.Time = start.UTC()
	r.MonitorID = m.ID
	if r.LatencyMs == 0 {
		r.LatencyMs = float64(time.Since(start).Microseconds()) / 1000
	}
	return r
}

func (c *Checker) http(ctx context.Context, m store.Monitor) store.CheckResult {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.Target, nil)
	if err != nil {
		return store.CheckResult{Error: "invalid url"}
	}
	req.Header.Set("User-Agent", "PulseGate-Pulse/1.0")
	res, err := c.client.Do(req)
	if err != nil {
		return store.CheckResult{Error: describe(err)}
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	r := store.CheckResult{StatusCode: res.StatusCode, LatencyMs: float64(time.Since(start).Microseconds()) / 1000}
	want := m.ExpectedStatus
	if want == 0 {
		want = 200
	}
	switch {
	case res.StatusCode != want:
		r.Error = fmt.Sprintf("status %d, expected %d", res.StatusCode, want)
	case m.Keyword != "" && !strings.Contains(string(body), m.Keyword):
		r.Error = fmt.Sprintf("keyword %q not found", m.Keyword)
	default:
		r.OK = true
	}
	return r
}

func (c *Checker) tcp(ctx context.Context, m store.Monitor) store.CheckResult {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", m.Target)
	if err != nil {
		return store.CheckResult{Error: describe(err)}
	}
	conn.Close()
	return store.CheckResult{OK: true}
}

func (c *Checker) ssl(ctx context.Context, m store.Monitor) store.CheckResult {
	host := m.Target
	if u, err := url.Parse(m.Target); err == nil && u.Host != "" {
		host = u.Host
	}
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(host, "443")
	}
	sni, _, _ := net.SplitHostPort(host)
	d := tls.Dialer{Config: &tls.Config{ServerName: sni}}
	conn, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		return store.CheckResult{Error: describe(err)}
	}
	defer conn.Close()
	certs := conn.(*tls.Conn).ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return store.CheckResult{Error: "no certificate"}
	}
	days := int(time.Until(certs[0].NotAfter).Hours() / 24)
	r := store.CheckResult{SSLDays: &days}
	if days < SSLWarnDays {
		r.Error = fmt.Sprintf("certificate expires in %d days", days)
	} else {
		r.OK = true
	}
	return r
}

// describe turns network errors into short, readable causes.
func describe(err error) string {
	var ne net.Error
	var dns *net.DNSError
	var certErr *tls.CertificateVerificationError
	s := err.Error()
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case errors.As(err, &dns):
		return "dns: host not found"
	case errors.As(err, &certErr):
		return "tls: certificate not trusted"
	case strings.Contains(s, "connection refused"):
		return "connection refused"
	case strings.Contains(s, "connection reset"):
		return "connection reset"
	case strings.Contains(s, "EOF"):
		return "connection closed"
	}
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

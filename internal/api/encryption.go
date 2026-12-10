package api

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/matinee/internal/remote"
)

// Post-quantum encryption check (Settings → Network → Encryption). It says
// whether the HTTPS people reach this server through agrees on a
// post-quantum key exchange. Matinee's own remote access port does by
// itself (internal/remote/keyexchange.go); an address served by a reverse
// proxy or ingress depends on that proxy, so the server connects to the
// address the way an up-to-date browser would and looks at what it agreed
// on. Only the handshake happens: nothing is sent or read after it, so the
// certificate isn't checked here.

// encryptionCheck is one address that was checked.
type encryptionCheck struct {
	// Kind is remote (Matinee's own remote access port), public (the
	// address set with MATINEE_PUBLIC_URL) or current (the HTTPS address
	// this page was opened through).
	Kind        string `json:"kind"`
	URL         string `json:"url,omitempty"`
	PostQuantum bool   `json:"postQuantum"`
	KeyExchange string `json:"keyExchange,omitempty"`
	// Problem is why the server couldn't connect to check.
	Problem string `json:"problem,omitempty"`
	// Connections and PostQuantumConnections count connections to the
	// remote access port since the server started.
	Connections            int64 `json:"connections,omitempty"`
	PostQuantumConnections int64 `json:"postQuantumConnections,omitempty"`
}

type encryptionView struct {
	// State is on (everything checked is post-quantum), partly, off,
	// unknown (no address could be checked) or none (no HTTPS in use).
	State  string            `json:"state"`
	Checks []encryptionCheck `json:"checks"`
}

// tlsProbe connects to addr (host:port) and returns the finished handshake.
type tlsProbe func(ctx context.Context, addr, serverName string) (tls.ConnectionState, error)

func dialTLSProbe(ctx context.Context, addr, serverName string) (tls.ConnectionState, error) {
	d := tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 5 * time.Second},
		// Go's default key exchanges, as current browsers offer them.
		Config: &tls.Config{ServerName: serverName, InsecureSkipVerify: true},
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return tls.ConnectionState{}, err
	}
	defer c.Close()
	return c.(*tls.Conn).ConnectionState(), nil
}

// probeCache keeps recent results, so opening Settings again doesn't
// connect out each time.
type probeCache struct {
	mu   sync.Mutex
	when map[string]time.Time
	got  map[string]encryptionCheck
}

const probeCacheFor = 2 * time.Minute

func (s *Server) getEncryption(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.encryption(r))
}

func (s *Server) encryption(r *http.Request) encryptionView {
	ctx := r.Context()
	var checks []encryptionCheck

	if s.Remote != nil && s.Remote.URL() != "" {
		c := encryptionCheck{Kind: "remote", URL: s.Remote.URL()}
		id, ok, err := s.Remote.CheckKeyExchange()
		switch {
		case err != nil:
			c.Problem = err.Error()
		case ok:
			c.PostQuantum, c.KeyExchange = remote.PostQuantum(id), id.String()
		}
		for _, k := range s.Remote.KeyExchanges() {
			c.Connections += k.Connections
			if k.PostQuantum {
				c.PostQuantumConnections += k.Connections
			}
		}
		if ok || err != nil {
			checks = append(checks, c)
		}
	}

	seen := map[string]bool{}
	if addr, name, ok := httpsAddr(s.PublicURL); ok {
		seen[addr] = true
		checks = append(checks, s.probeAddress(ctx, "public", s.PublicURL, addr, name))
	}
	// The page itself may come through a proxy at another HTTPS address.
	if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") == "https" {
		host := r.Header.Get("X-Forwarded-Host")
		if host == "" {
			host = r.Host
		}
		u := "https://" + strings.TrimSpace(strings.Split(host, ",")[0])
		if addr, name, ok := httpsAddr(u); ok && !seen[addr] {
			checks = append(checks, s.probeAddress(ctx, "current", u, addr, name))
		}
	}

	v := encryptionView{State: "none", Checks: checks}
	if checks == nil {
		v.Checks = []encryptionCheck{}
		return v
	}
	var pq, classic int
	for _, c := range checks {
		switch {
		case c.Problem != "" && c.KeyExchange == "":
		case c.PostQuantum:
			pq++
		default:
			classic++
		}
	}
	switch {
	case pq > 0 && classic == 0:
		v.State = "on"
	case pq > 0:
		v.State = "partly"
	case classic > 0:
		v.State = "off"
	default:
		v.State = "unknown"
	}
	return v
}

// httpsAddr gives the host:port and server name to check for an https://
// address.
func httpsAddr(raw string) (addr, name string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return "", "", false
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	return net.JoinHostPort(u.Hostname(), port), u.Hostname(), true
}

func (s *Server) probeAddress(ctx context.Context, kind, rawURL, addr, name string) encryptionCheck {
	pc := &s.probes
	pc.mu.Lock()
	if t, ok := pc.when[addr]; ok && time.Since(t) < probeCacheFor {
		c := pc.got[addr]
		pc.mu.Unlock()
		c.Kind, c.URL = kind, rawURL
		return c
	}
	pc.mu.Unlock()

	probe := s.TLSProbe
	if probe == nil {
		probe = dialTLSProbe
	}
	c := encryptionCheck{Kind: kind, URL: rawURL}
	cs, err := probe(ctx, addr, name)
	if err != nil {
		c.Problem = err.Error()
	} else {
		c.PostQuantum, c.KeyExchange = remote.PostQuantum(cs.CurveID), cs.CurveID.String()
		if cs.CurveID == 0 {
			c.KeyExchange = "RSA"
		}
	}

	pc.mu.Lock()
	if pc.when == nil {
		pc.when, pc.got = map[string]time.Time{}, map[string]encryptionCheck{}
	}
	pc.when[addr], pc.got[addr] = time.Now(), c
	pc.mu.Unlock()
	return c
}

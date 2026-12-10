package remote

import (
	"crypto/tls"
	"net"
	"sort"
	"sync"
	"time"
)

// Post-quantum key exchange. The remote access port agrees on its
// encryption keys with a hybrid of X25519 and ML-KEM (X25519MLKEM768, and
// the P-256/P-384 versions) whenever the app or browser offers one, and
// falls back to plain X25519 or P-256 for those that don't. Go's TLS does
// this by default, so the config below leaves CurvePreferences unset: a
// list there would also have to be kept up to date by hand. The test
// makes sure nobody turns it off by accident.
//
// The certificate itself is still signed the classic way, since Let's
// Encrypt doesn't issue post-quantum certificates. That only matters to
// someone who can break the signature while the connection is being made;
// recorded traffic, which is what a future quantum computer threatens, is
// protected by the key exchange alone.
//
// keyExchanges counts what each connection agreed on, so Settings can say
// how many connections were post-quantum and the admin can see which
// devices aren't there yet.

// KeyExchange is how many connections agreed on one key exchange.
type KeyExchange struct {
	Name        string `json:"name"`
	PostQuantum bool   `json:"postQuantum"`
	Connections int64  `json:"connections"`
}

type keyExchangeCounts struct {
	mu sync.Mutex
	n  map[tls.CurveID]int64
}

func (k *keyExchangeCounts) add(id tls.CurveID) {
	if id == 0 { // TLS 1.2 with RSA key exchange, which Go doesn't offer
		return
	}
	k.mu.Lock()
	if k.n == nil {
		k.n = map[tls.CurveID]int64{}
	}
	k.n[id]++
	k.mu.Unlock()
}

// list is the counts, most used first.
func (k *keyExchangeCounts) list() []KeyExchange {
	k.mu.Lock()
	out := make([]KeyExchange, 0, len(k.n))
	for id, n := range k.n {
		out = append(out, KeyExchange{Name: id.String(), PostQuantum: PostQuantum(id), Connections: n})
	}
	k.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Connections != out[j].Connections {
			return out[i].Connections > out[j].Connections
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// PostQuantum says whether a TLS key exchange resists a quantum computer.
func PostQuantum(id tls.CurveID) bool {
	switch id {
	case tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.SecP384r1MLKEM1024:
		return true
	}
	return false
}

// KeyExchanges reports what connections to the remote access port agreed
// on since the server started.
func (m *Manager) KeyExchanges() []KeyExchange { return m.keyExchanges.list() }

// countKeyExchange records what a finished handshake agreed on.
func (m *Manager) countKeyExchange(cs tls.ConnectionState) { m.keyExchanges.add(cs.CurveID) }

// selfCheckName marks the handshake CheckKeyExchange makes, so it isn't
// counted as a connection.
const selfCheckName = "matinee-self-check.invalid"

// CheckKeyExchange makes a handshake with the remote access port's own TLS
// settings, in memory, as an up-to-date app would, and reports what they
// agreed on. ok is false while there's no certificate to serve yet.
func (m *Manager) CheckKeyExchange() (id tls.CurveID, ok bool, err error) {
	if m.cert.Load() == nil {
		return 0, false, nil
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	deadline := time.Now().Add(5 * time.Second)
	a.SetDeadline(deadline)
	b.SetDeadline(deadline)
	errc := make(chan error, 1)
	go func() { errc <- tls.Server(a, m.tlsConfig()).Handshake() }()
	// Only the key exchange matters here, not who the certificate is for.
	c := tls.Client(b, &tls.Config{ServerName: selfCheckName, InsecureSkipVerify: true})
	if err := c.Handshake(); err != nil {
		return 0, true, err
	}
	if err := <-errc; err != nil {
		return 0, true, err
	}
	return c.ConnectionState().CurveID, true, nil
}

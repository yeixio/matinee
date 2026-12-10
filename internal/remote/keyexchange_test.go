package remote

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"testing"
	"time"
)

func testCert(t *testing.T) *tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "203.0.113.5"},
		IPAddresses:  []net.IP{net.ParseIP("203.0.113.5")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// handshake connects a client with the given settings to the remote access
// port's TLS config and returns what they agreed on.
func handshake(t *testing.T, m *Manager, client *tls.Config) tls.ConnectionState {
	t.Helper()
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	srv := tls.Server(a, m.tlsConfig())
	errc := make(chan error, 1)
	go func() { errc <- srv.Handshake() }()
	client.InsecureSkipVerify = true
	c := tls.Client(b, client)
	if err := c.Handshake(); err != nil {
		t.Fatalf("client handshake: %v", err)
	}
	if err := <-errc; err != nil {
		t.Fatalf("server handshake: %v", err)
	}
	return c.ConnectionState()
}

// The remote access port must agree on a post-quantum key exchange with
// clients that offer one, and still serve those that don't.
func TestRemoteTLSPostQuantum(t *testing.T) {
	m := &Manager{}
	m.cert.Store(testCert(t))

	if got := handshake(t, m, &tls.Config{}).CurveID; got != tls.X25519MLKEM768 {
		t.Errorf("default client agreed on %v, want X25519MLKEM768", got)
	}
	// Apple's and other stacks may offer the P-256 hybrid alone.
	if got := handshake(t, m, &tls.Config{CurvePreferences: []tls.CurveID{tls.SecP256r1MLKEM768}}).CurveID; got != tls.SecP256r1MLKEM768 {
		t.Errorf("P-256 hybrid client agreed on %v", got)
	}
	// Older apps and TVs offer only classic curves.
	if got := handshake(t, m, &tls.Config{CurvePreferences: []tls.CurveID{tls.X25519}}).CurveID; got != tls.X25519 {
		t.Errorf("classic client agreed on %v, want X25519", got)
	}
	if got := handshake(t, m, &tls.Config{MaxVersion: tls.VersionTLS12}).CurveID; got != tls.X25519 {
		t.Errorf("TLS 1.2 client agreed on %v, want X25519", got)
	}

	got := m.KeyExchanges()
	want := []KeyExchange{
		{Name: "X25519", PostQuantum: false, Connections: 2},
		{Name: "SecP256r1MLKEM768", PostQuantum: true, Connections: 1},
		{Name: "X25519MLKEM768", PostQuantum: true, Connections: 1},
	}
	if len(got) != len(want) {
		t.Fatalf("KeyExchanges() = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("KeyExchanges()[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestCheckKeyExchange(t *testing.T) {
	m := &Manager{}
	if _, ok, _ := m.CheckKeyExchange(); ok {
		t.Error("checked without a certificate")
	}
	m.cert.Store(testCert(t))
	id, ok, err := m.CheckKeyExchange()
	if !ok || err != nil || id != tls.X25519MLKEM768 {
		t.Errorf("CheckKeyExchange() = %v, %v, %v", id, ok, err)
	}
	if n := len(m.KeyExchanges()); n != 0 {
		t.Errorf("the self-check was counted as a connection: %+v", m.KeyExchanges())
	}
}

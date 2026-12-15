package auth

import (
	"crypto/tls"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// handshake runs one TLS handshake between server and client over a pipe
// and returns what the client negotiated.
func handshake(t *testing.T, server, client *tls.Config) tls.ConnectionState {
	t.Helper()
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	errs := make(chan error, 1)
	go func() {
		s := tls.Server(a, server)
		errs <- s.Handshake()
	}()
	c := tls.Client(b, client)
	if err := c.Handshake(); err != nil {
		t.Fatal(err)
	}
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	return c.ConnectionState()
}

// Connections between paired computers agree their keys with hybrid
// post-quantum key exchange, X25519 with ML-KEM-768, so traffic recorded
// now can't be read later with a quantum computer (#1569). Setting
// CurvePreferences anywhere would drop it: this test notices.
func TestPairedComputersUsePostQuantumKeyExchange(t *testing.T) {
	id, err := LoadOrCreateIdentity(NewSecretStore(t.TempDir()), "node-1")
	if err != nil {
		t.Fatal(err)
	}
	server, err := id.ServerTLSConfig()
	if err != nil {
		t.Fatal(err)
	}
	st := handshake(t, server, PinnedTLSConfig(id.Fingerprint()))
	if st.CurveID != tls.X25519MLKEM768 {
		t.Fatalf("key exchange %v, want X25519MLKEM768", st.CurveID)
	}
	if !PostQuantum(st) {
		t.Fatal("PostQuantum says no")
	}
}

// The API's own certificate, which phones and browsers reach, does the
// same with any client that offers it, and still serves one that doesn't.
func TestAPIUsesPostQuantumKeyExchange(t *testing.T) {
	cert, err := APICertificate(NewSecretStore(t.TempDir()))
	if err != nil {
		t.Skip("no API certificate here: ", err)
	}
	server := APITLSConfig(cert)
	st := handshake(t, server, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // test
	if st.CurveID != tls.X25519MLKEM768 {
		t.Fatalf("key exchange %v, want X25519MLKEM768", st.CurveID)
	}
	old := handshake(t, server, &tls.Config{InsecureSkipVerify: true, CurvePreferences: []tls.CurveID{tls.X25519}, MaxVersion: tls.VersionTLS12}) //nolint:gosec // test
	if PostQuantum(old) {
		t.Fatal("an old client's classical exchange counted as post-quantum")
	}
}

// No code outside tests pins TLS key exchanges: CurvePreferences replaces
// Go's default list, which is what offers ML-KEM.
func TestNothingPinsKeyExchanges(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == "web") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), "CurvePreferences") {
			t.Errorf("%s sets CurvePreferences, which drops post-quantum key exchange (#1569)", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

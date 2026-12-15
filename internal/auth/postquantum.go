package auth

import (
	"crypto/tls"
	"strings"
)

// Post-quantum key exchange (#1569). Go's crypto/tls offers hybrid X25519
// with ML-KEM-768 (FIPS 203) first on TLS 1.3, as long as no config replaces
// its list of key exchanges, so traffic recorded now can't be read later with a
// quantum computer. Every config here leaves it alone; tests check it.

// PostQuantum reports a connection whose keys were agreed with a hybrid
// post-quantum key exchange.
func PostQuantum(st tls.ConnectionState) bool {
	return strings.Contains(st.CurveID.String(), "MLKEM")
}

// KeyExchange names a connection's key exchange, such as X25519MLKEM768,
// or "" before a handshake.
func KeyExchange(st tls.ConnectionState) string {
	if !st.HandshakeComplete || st.CurveID == 0 {
		return ""
	}
	return st.CurveID.String()
}

// APITLSConfig serves the API's certificate. TLS 1.2 stays for older
// phones and browsers; TLS 1.3 clients get the post-quantum exchange.
func APITLSConfig(cert tls.Certificate) *tls.Config {
	return &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
}

package api

import (
	"crypto/tls"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

// /tls says how the asking connection agreed its keys (#1569).
func TestTLSReportsPostQuantumKeyExchange(t *testing.T) {
	s := &Server{tlsInfo: APITLS{Enabled: true}}
	req := httptest.NewRequest("GET", "/api/v1/tls", nil)
	req.TLS = &tls.ConnectionState{HandshakeComplete: true, CurveID: tls.X25519MLKEM768}
	w := httptest.NewRecorder()
	s.handleTLS(w, req)
	var got APITLS
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !got.PostQuantum || got.KeyExchange != "X25519MLKEM768" {
		t.Fatalf("%+v", got)
	}
	req.TLS = &tls.ConnectionState{HandshakeComplete: true, CurveID: tls.X25519}
	w = httptest.NewRecorder()
	s.handleTLS(w, req)
	got = APITLS{}
	_ = json.NewDecoder(w.Body).Decode(&got)
	if got.PostQuantum || got.KeyExchange != "X25519" {
		t.Fatalf("classical: %+v", got)
	}
}

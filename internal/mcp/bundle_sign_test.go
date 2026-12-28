package mcp

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/binary"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/cryptobyte"
	cbasn1 "golang.org/x/crypto/cryptobyte/asn1"
)

// signer is a certificate and its key.
type signer struct {
	cert *x509.Certificate
	key  crypto.Signer
}

// newSigner makes a certificate for name, issued by from, or by itself.
func newSigner(t *testing.T, name string, from *signer, change func(c *x509.Certificate)) *signer {
	t.Helper()
	var key crypto.Signer
	var err error
	if from == nil {
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	} else {
		key, err = rsa.GenerateKey(rand.Reader, 2048)
	}
	if err != nil {
		t.Fatal(err)
	}
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	c := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(48 * time.Hour),
		IsCA: from == nil, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
	}
	if from != nil {
		c.KeyUsage, c.ExtKeyUsage = x509.KeyUsageDigitalSignature, []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning}
	}
	if change != nil {
		change(c)
	}
	by, byKey := c, key
	if from != nil {
		by, byKey = from.cert, from.key
	}
	der, err := x509.CreateCertificate(rand.Reader, c, by, key.Public(), byKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &signer{cert, key}
}

// signBundle adds a signature block as `mcpb sign` does. extra goes in the
// signature's unsigned part, where anyone could put it.
func signBundle(t *testing.T, content []byte, by *signer, extra []byte) *bytes.Buffer {
	t.Helper()
	oid := func(b *cryptobyte.Builder, id asn1.ObjectIdentifier) { b.AddASN1ObjectIdentifier(id) }
	sum := sha256.Sum256(content)
	attrs := func(tag cbasn1.Tag) []byte {
		var b cryptobyte.Builder
		b.AddASN1(tag, func(b *cryptobyte.Builder) {
			b.AddASN1(cbasn1.SEQUENCE, func(b *cryptobyte.Builder) {
				oid(b, oidContentType)
				b.AddASN1(cbasn1.SET, func(b *cryptobyte.Builder) { oid(b, oidData) })
			})
			b.AddASN1(cbasn1.SEQUENCE, func(b *cryptobyte.Builder) {
				oid(b, oidMessageDigest)
				b.AddASN1(cbasn1.SET, func(b *cryptobyte.Builder) { b.AddASN1OctetString(sum[:]) })
			})
		})
		return b.BytesOrPanic()
	}
	signed := sha256.Sum256(attrs(cbasn1.SET))
	sig, err := by.key.Sign(rand.Reader, signed[:], crypto.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	keyKind := oidECKey
	if _, ok := by.key.(*rsa.PrivateKey); ok {
		keyKind = oidRSA
	}
	algo := func(b *cryptobyte.Builder, id asn1.ObjectIdentifier) {
		b.AddASN1(cbasn1.SEQUENCE, func(b *cryptobyte.Builder) { oid(b, id); b.AddASN1NULL() })
	}
	tag0, tag1 := cbasn1.Tag(0).ContextSpecific().Constructed(), cbasn1.Tag(1).ContextSpecific().Constructed()
	var b cryptobyte.Builder
	b.AddASN1(cbasn1.SEQUENCE, func(b *cryptobyte.Builder) {
		oid(b, oidSignedData)
		b.AddASN1(tag0, func(b *cryptobyte.Builder) {
			b.AddASN1(cbasn1.SEQUENCE, func(b *cryptobyte.Builder) {
				b.AddASN1Int64(1)
				b.AddASN1(cbasn1.SET, func(b *cryptobyte.Builder) { algo(b, signHashes[0].oid) })
				b.AddASN1(cbasn1.SEQUENCE, func(b *cryptobyte.Builder) { oid(b, oidData) })
				b.AddASN1(tag0, func(b *cryptobyte.Builder) { b.AddBytes(by.cert.Raw) })
				b.AddASN1(cbasn1.SET, func(b *cryptobyte.Builder) {
					b.AddASN1(cbasn1.SEQUENCE, func(b *cryptobyte.Builder) {
						b.AddASN1Int64(1)
						b.AddASN1(cbasn1.SEQUENCE, func(b *cryptobyte.Builder) {
							b.AddBytes(by.cert.RawIssuer)
							b.AddASN1BigInt(by.cert.SerialNumber)
						})
						algo(b, signHashes[0].oid)
						b.AddBytes(attrs(tag0))
						algo(b, keyKind)
						b.AddASN1OctetString(sig)
						if extra != nil {
							b.AddASN1(tag1, func(b *cryptobyte.Builder) { b.AddBytes(extra) })
						}
					})
				})
			})
		})
	})
	der := b.BytesOrPanic()
	out := bytes.NewBuffer(bytes.Clone(content))
	out.WriteString(signHeader)
	out.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(der))))
	out.Write(der)
	out.WriteString(signFooter)
	return out
}

func TestSignedBundles(t *testing.T) {
	h := bundleHarness(t)
	root := newSigner(t, "Test Authority", nil, nil)
	h.m.signRoots = x509.NewCertPool()
	h.m.signRoots.AddCert(root.cert)
	plain := fakeBundle(t, nil).Bytes()
	ana := newSigner(t, "Ana\u202e Weather Ltd", root, nil)

	for name, c := range map[string]struct {
		file             *bytes.Buffer
		state, publisher string
	}{
		"not signed":    {bytes.NewBuffer(plain), SignedNone, ""},
		"signed":        {signBundle(t, plain, ana, nil), SignedValid, "Ana Weather Ltd"},
		"self-signed":   {signBundle(t, plain, newSigner(t, "Ana Weather Ltd", nil, func(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning} }), nil), SignedUnknown, ""},
		"for a website": {signBundle(t, plain, newSigner(t, "ana.example", root, func(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth} }), nil), SignedUnknown, ""},
		"for anything":  {signBundle(t, plain, newSigner(t, "ana.example", root, func(c *x509.Certificate) { c.ExtKeyUsage = nil }), nil), SignedUnknown, ""},
		"ended":         {signBundle(t, plain, newSigner(t, "Ana Weather Ltd", root, func(c *x509.Certificate) { c.NotAfter = time.Now().Add(-time.Hour) }), nil), SignedExpired, "Ana Weather Ltd"},
		"not a signature": {bytes.NewBuffer(append(append(bytes.Clone(plain), signHeader+"\x03\x00\x00\x00abc"...), signFooter...)),
			SignedUnknown, ""},
	} {
		b, err := h.m.ReadBundle(c.file, "")
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if b.Signature != c.state || b.Publisher != c.publisher || (b.Issuer == "Test Authority") != (c.publisher != "") {
			t.Errorf("%s: %q by %q, from %q", name, b.Signature, b.Publisher, b.Issuer)
		}
	}

	changed := signBundle(t, plain, ana, nil).Bytes()
	changed[bytes.Index(changed, []byte("server/run"))-20]++
	if _, err := h.m.ReadBundle(bytes.NewReader(changed), ""); !errors.Is(err, errBundleChanged) {
		t.Errorf("a changed file: %v", err)
	}
	// Another's signature over the same file isn't Ana's.
	forged := signBundle(t, plain, &signer{ana.cert, newSigner(t, "Bo", root, nil).key}, nil)
	if _, err := h.m.ReadBundle(forged, ""); !errors.Is(err, errBundleChanged) {
		t.Errorf("a forged signature: %v", err)
	}
}

// What anyone can add to a signed file is never what gets installed.
func TestSignedBundleHidesNoSecondZIP(t *testing.T) {
	h := bundleHarness(t)
	root := newSigner(t, "Test Authority", nil, nil)
	h.m.signRoots = x509.NewCertPool()
	h.m.signRoots.AddCert(root.cert)
	other := fakeBundle(t, func(m map[string]any) { m["display_name"] = "Something else" }).Bytes()
	file := signBundle(t, fakeBundle(t, nil).Bytes(), newSigner(t, "Ana", root, nil), other)
	if z, err := zip.NewReader(bytes.NewReader(file.Bytes()), int64(file.Len())); err != nil || len(z.File) == 0 {
		t.Fatalf("the hidden ZIP isn't found by a plain reader, so this tests nothing: %v", err)
	}
	b, err := h.m.ReadBundle(file, "")
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "Weather station" || b.Signature != SignedValid {
		t.Fatalf("read %q, %s", b.Name, b.Signature)
	}
}

func TestUpdateFromAnotherPublisher(t *testing.T) {
	h := bundleHarness(t)
	ctx := context.Background()
	root := newSigner(t, "Test Authority", nil, nil)
	h.m.signRoots = x509.NewCertPool()
	h.m.signRoots.AddCert(root.cert)
	ana := newSigner(t, "Ana Ltd", root, nil)
	version := func(v, author string) []byte {
		return fakeBundle(t, func(m map[string]any) { m["version"], m["author"] = v, author }).Bytes()
	}
	b, err := h.m.ReadBundle(signBundle(t, version("1.0.0", "Ana"), ana, nil), "")
	if err != nil {
		t.Fatal(err)
	}
	added, err := h.m.Add(ctx, AddRequest{Bundle: b.ID, Values: map[string]string{"pin": "x"}, Network: &[]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if p := added.Server.Plugin; p == nil || p.Publisher != "Ana Ltd" {
		t.Fatalf("plugin = %+v", p)
	}
	read := func(f *bytes.Buffer) string {
		b, err := h.m.ReadBundle(f, "")
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join([]string{b.InstalledPublisher, b.InstalledAuthor}, "|")
	}
	// The same publisher, with a new certificate and another author's name.
	if got := read(signBundle(t, version("1.1.0", "Ana and Bo"), newSigner(t, "Ana Ltd", root, nil), nil)); got != "|" {
		t.Errorf("same publisher: %q", got)
	}
	if got := read(signBundle(t, version("1.1.0", "Ana"), newSigner(t, "Bo Ltd", root, nil), nil)); got != "Ana Ltd|" {
		t.Errorf("another publisher: %q", got)
	}
	if got := read(bytes.NewBuffer(version("1.1.0", "Ana"))); got != "Ana Ltd|" {
		t.Errorf("no signature: %q", got)
	}
}

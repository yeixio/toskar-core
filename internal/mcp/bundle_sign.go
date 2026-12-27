package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"crypto/x509"
	"encoding/asn1"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"hash"
	"io"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/cryptobyte"
	cbasn1 "golang.org/x/crypto/cryptobyte/asn1"
)

// A signed bundle ends with a block that isn't part of the ZIP: a marker, the
// length of a PKCS#7 signature over everything before the block, the
// signature, and another marker. `mcpb sign` writes it.
//
// A signature says who made a file, not that it is safe. The name counts only
// when an authority this computer trusts for signing programs vouches for it.
const (
	signHeader = "MCPB_SIG_V1"
	signFooter = "MCPB_SIG_END"
	maxSignEnd = 1 << 20
)

// What a bundle's signature amounts to.
const (
	SignedNone = "none"
	// SignedUnknown is a signature nobody this computer trusts vouches
	// for, such as one a person made for themselves.
	SignedUnknown = "unknown"
	SignedValid   = "signed"
	// SignedExpired is one whose certificate has ended since. The name was
	// checked, but nothing proves the file was signed in time.
	SignedExpired = "expired"
)

var errBundleChanged = errors.New("that file was changed after it was signed. Download it again from who made it")

// signature is a checked one. Publisher and Issuer are set only when the
// name is vouched for.
type signature struct {
	State, Publisher, Issuer string
}

// unsignedPart reads a signed file with zeros in place of its signature
// block, so a second ZIP directory hidden there is never what gets installed.
type unsignedPart struct {
	r   io.ReaderAt
	end int64
}

func (u unsignedPart) ReadAt(p []byte, off int64) (int, error) {
	n, err := u.r.ReadAt(p, off)
	if from := u.end - off; from < int64(n) {
		clear(p[max(from, 0):n])
	}
	return n, err
}

// signBlock finds the signature at a file's end, and where it starts.
func signBlock(f io.ReaderAt, size int64) (sig []byte, at int64) {
	tail := make([]byte, min(size, maxSignEnd))
	if _, err := f.ReadAt(tail, size-int64(len(tail))); err != nil && !errors.Is(err, io.EOF) {
		return nil, size
	}
	body, ok := bytes.CutSuffix(tail, []byte(signFooter))
	if !ok {
		return nil, size
	}
	for before := body; ; {
		i := bytes.LastIndex(before, []byte(signHeader))
		if i < 0 {
			return nil, size
		}
		rest := body[i+len(signHeader):]
		if len(rest) >= 4 && int64(binary.LittleEndian.Uint32(rest)) == int64(len(rest)-4) {
			return rest[4:], size - int64(len(tail)) + int64(i)
		}
		before = before[:i]
	}
}

// signedData is what matters of a PKCS#7 signature.
type signedData struct {
	certs []*x509.Certificate
	leaf  *x509.Certificate
	algo  x509.SignatureAlgorithm
	hash  func() hash.Hash
	// attrs is what was signed, and digest the file's hash in it.
	attrs, digest, sig []byte
}

var (
	oidSignedData    = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 2}
	oidData          = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 1}
	oidContentType   = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 3}
	oidMessageDigest = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 4}
	oidRSA           = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 1}
	oidECKey         = asn1.ObjectIdentifier{1, 2, 840, 10045, 2, 1}
)

// signHashes are the hashes taken, with the signature kinds that go with each.
var signHashes = []struct {
	oid, rsa, ecdsa asn1.ObjectIdentifier
	new             func() hash.Hash
	rsaAlgo, ecAlgo x509.SignatureAlgorithm
}{
	{asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 1}, asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 11}, asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 2}, sha256.New, x509.SHA256WithRSA, x509.ECDSAWithSHA256},
	{asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 2}, asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 12}, asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 3}, sha512.New384, x509.SHA384WithRSA, x509.ECDSAWithSHA384},
	{asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 3}, asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 13}, asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 4}, sha512.New, x509.SHA512WithRSA, x509.ECDSAWithSHA512},
}

// parseSigned reads a detached PKCS#7 signature by one signer. It reports
// false for one of a kind Toskar doesn't know.
func parseSigned(der []byte) (*signedData, bool) {
	tag0, tag1 := cbasn1.Tag(0).ContextSpecific(), cbasn1.Tag(1).ContextSpecific()
	in := cryptobyte.String(der)
	var outer, wrapped, sd, algs, content, certs, signers, signer cryptobyte.String
	var kind asn1.ObjectIdentifier
	var version int
	if !in.ReadASN1(&outer, cbasn1.SEQUENCE) || !outer.ReadASN1ObjectIdentifier(&kind) || !kind.Equal(oidSignedData) ||
		!outer.ReadASN1(&wrapped, tag0.Constructed()) || !wrapped.ReadASN1(&sd, cbasn1.SEQUENCE) ||
		!sd.ReadASN1Integer(&version) || !sd.ReadASN1(&algs, cbasn1.SET) || !sd.ReadASN1(&content, cbasn1.SEQUENCE) ||
		!content.ReadASN1ObjectIdentifier(&kind) || !kind.Equal(oidData) || !content.Empty() ||
		!sd.ReadASN1(&certs, tag0.Constructed()) || !sd.SkipOptionalASN1(tag1.Constructed()) ||
		!sd.ReadASN1(&signers, cbasn1.SET) || !signers.ReadASN1(&signer, cbasn1.SEQUENCE) || !signers.Empty() {
		return nil, false
	}
	var out signedData
	for !certs.Empty() {
		var raw cryptobyte.String
		if !certs.ReadASN1Element(&raw, cbasn1.SEQUENCE) || len(out.certs) == 20 {
			return nil, false
		}
		c, err := x509.ParseCertificate(raw)
		if err != nil {
			return nil, false
		}
		out.certs = append(out.certs, c)
	}

	var who, digestAlg, sigAlg, attrs, sig cryptobyte.String
	var digestOID, sigOID asn1.ObjectIdentifier
	var tag cbasn1.Tag
	if !signer.ReadASN1Integer(&version) || !signer.ReadAnyASN1(&who, &tag) {
		return nil, false
	}
	switch tag {
	case cbasn1.SEQUENCE:
		var issuer cryptobyte.String
		serial := new(big.Int)
		if !who.ReadASN1Element(&issuer, cbasn1.SEQUENCE) || !who.ReadASN1Integer(serial) {
			return nil, false
		}
		for _, c := range out.certs {
			if bytes.Equal(c.RawIssuer, issuer) && c.SerialNumber.Cmp(serial) == 0 {
				out.leaf = c
				break
			}
		}
	case tag0:
		for _, c := range out.certs {
			if len(who) > 0 && bytes.Equal(c.SubjectKeyId, who) {
				out.leaf = c
				break
			}
		}
	}
	if out.leaf == nil || !signer.ReadASN1(&digestAlg, cbasn1.SEQUENCE) || !digestAlg.ReadASN1ObjectIdentifier(&digestOID) ||
		!signer.ReadASN1Element(&attrs, tag0.Constructed()) ||
		!signer.ReadASN1(&sigAlg, cbasn1.SEQUENCE) || !sigAlg.ReadASN1ObjectIdentifier(&sigOID) ||
		!signer.ReadASN1(&sig, cbasn1.OCTET_STRING) {
		return nil, false
	}
	for _, h := range signHashes {
		if !h.oid.Equal(digestOID) {
			continue
		}
		out.hash = h.new
		switch {
		case sigOID.Equal(oidRSA), sigOID.Equal(h.rsa):
			out.algo = h.rsaAlgo
		case sigOID.Equal(oidECKey), sigOID.Equal(h.ecdsa):
			out.algo = h.ecAlgo
		}
	}
	if out.algo == x509.UnknownSignatureAlgorithm {
		return nil, false
	}
	// They are signed as the SET they stand for, not with the tag they
	// carry here.
	out.attrs = append([]byte{byte(cbasn1.SET)}, attrs[1:]...)
	out.sig = sig

	var list cryptobyte.String
	if !attrs.ReadASN1(&list, tag0.Constructed()) {
		return nil, false
	}
	typed := false
	for !list.Empty() {
		var attr, values cryptobyte.String
		var id asn1.ObjectIdentifier
		if !list.ReadASN1(&attr, cbasn1.SEQUENCE) || !attr.ReadASN1ObjectIdentifier(&id) || !attr.ReadASN1(&values, cbasn1.SET) {
			return nil, false
		}
		switch {
		case id.Equal(oidContentType):
			if typed || !values.ReadASN1ObjectIdentifier(&kind) || !kind.Equal(oidData) || !values.Empty() {
				return nil, false
			}
			typed = true
		case id.Equal(oidMessageDigest):
			var d cryptobyte.String
			if out.digest != nil || !values.ReadASN1(&d, cbasn1.OCTET_STRING) || len(d) == 0 || !values.Empty() {
				return nil, false
			}
			out.digest = d
		}
	}
	return &out, typed && out.digest != nil
}

// checkSignature reads a bundle's signature. It fails for a file that isn't
// what was signed. Where the block starts is where the bundle ends.
func (m *Manager) checkSignature(f io.ReaderAt, size int64) (signature, int64, error) {
	raw, at := signBlock(f, size)
	if raw == nil {
		return signature{State: SignedNone}, size, nil
	}
	p, ok := parseSigned(raw)
	if !ok {
		return signature{State: SignedUnknown}, at, nil
	}
	h := p.hash()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, at)); err != nil {
		return signature{}, 0, err
	}
	if subtle.ConstantTimeCompare(h.Sum(nil), p.digest) != 1 || p.leaf.CheckSignature(p.algo, p.attrs, p.sig) != nil {
		return signature{}, 0, errBundleChanged
	}
	name := certName(p.leaf.Subject.CommonName, p.leaf.Subject.Organization)
	if name == "" || !slices.Contains(p.leaf.ExtKeyUsage, x509.ExtKeyUsageCodeSigning) {
		return signature{State: SignedUnknown}, at, nil
	}
	out := signature{State: SignedValid, Publisher: name, Issuer: certName(p.leaf.Issuer.CommonName, p.leaf.Issuer.Organization)}
	now := m.now()
	if now.After(p.leaf.NotAfter) {
		out.State, now = SignedExpired, p.leaf.NotAfter.Add(-time.Second)
	}
	if err := m.vouched(p, now); err != nil {
		m.logger.Info("a plugin's signature isn't vouched for", "err", err)
		return signature{State: SignedUnknown}, at, nil
	}
	return out, at, nil
}

// certName is a name in a certificate, fit to show.
func certName(common string, org []string) string {
	if strings.TrimSpace(common) == "" && len(org) > 0 {
		common = org[0]
	}
	return truncate(strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, common)), 200)
}

// vouched checks that a certificate traces to an authority this computer
// trusts, for signing programs. It doesn't ask the internet whether the
// certificate was withdrawn.
func (m *Manager) vouched(p *signedData, now time.Time) error {
	if m.signRoots == nil && runtime.GOOS == "darwin" {
		return macVouched(p, now)
	}
	between := x509.NewCertPool()
	for _, c := range p.certs {
		if c != p.leaf {
			between.AddCert(c)
		}
	}
	_, err := p.leaf.Verify(x509.VerifyOptions{Roots: m.signRoots, Intermediates: between, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning}})
	return err
}

// macVouched asks macOS, since Go only asks it about websites' certificates.
func macVouched(p *signedData, now time.Time) error {
	dir, err := os.MkdirTemp("", "toskar-signature-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	// -L keeps it from fetching anything.
	args := []string{"verify-cert", "-q", "-L", "-p", "codeSign", "-d", now.UTC().Format("2006-01-02-15:04:05")}
	chain := []*x509.Certificate{p.leaf}
	for _, c := range p.certs {
		if c != p.leaf {
			chain = append(chain, c)
		}
	}
	for i, c := range chain {
		file := filepath.Join(dir, strconv.Itoa(i)+".pem")
		if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}), 0o600); err != nil {
			return err
		}
		args = append(args, "-c", file)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/security", args...).Run()
}

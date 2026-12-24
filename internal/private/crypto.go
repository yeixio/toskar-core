package private

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

const keyLen = chacha20poly1305.KeySize

// errSealed is a box that this key doesn't open.
var errSealed = errors.New("the key doesn't open this")

func random(n int) ([]byte, error) {
	b := make([]byte, n)
	_, err := rand.Read(b)
	return b, err
}

// seal encrypts plain with key, bound to what it is and whose (about), so a
// box copied to another row doesn't open there. The random nonce goes first:
// XChaCha20-Poly1305's is long enough never to repeat by chance.
func seal(key, plain []byte, about string) ([]byte, error) {
	box, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce, err := random(box.NonceSize())
	if err != nil {
		return nil, err
	}
	return box.Seal(nonce, nonce, plain, []byte(about)), nil
}

func unseal(key, sealed []byte, about string) ([]byte, error) {
	box, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	if len(sealed) < box.NonceSize() {
		return nil, errSealed
	}
	plain, err := box.Open(nil, sealed[:box.NonceSize()], sealed[box.NonceSize():], []byte(about))
	if err != nil {
		return nil, errSealed
	}
	return plain, nil
}

// stretch makes a key from a passphrase, slowly, since a copy of the database
// lets someone guess at it: argon2id with RFC 9106's 64 MiB setting.
func stretch(passphrase string, salt []byte) []byte {
	return argon2.IDKey([]byte(passphrase), salt, 3, 64*1024, 4, keyLen)
}

var recoveryAlphabet = base32.StdEncoding.WithPadding(base32.NoPadding)

// newRecoveryCode is 160 random bits as eight groups of four letters.
func newRecoveryCode() (string, error) {
	b, err := random(20)
	if err != nil {
		return "", err
	}
	code := recoveryAlphabet.EncodeToString(b)
	var groups []string
	for len(code) > 0 {
		groups, code = append(groups, code[:4]), code[4:]
	}
	return strings.Join(groups, "-"), nil
}

// tidyRecovery is a recovery code as it was made, however it was typed.
func tidyRecovery(code string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'A' && r <= 'Z', r >= '2' && r <= '7':
			return r
		case r == '0':
			return 'O'
		case r == '1':
			return 'I'
		case r == '8':
			return 'B'
		}
		return -1
	}, strings.ToUpper(code))
}

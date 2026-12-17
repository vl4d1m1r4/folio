package payments

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
)

// ErrUnreadable means a stored secret could not be decrypted (wrong commerce
// secret, wrong provider/mode, or a corrupt blob).
var ErrUnreadable = errors.New("payments: stored secret is unreadable")

// Cipher encrypts payment credentials with AES-256-GCM. It is a value type and
// safe for concurrent use.
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher derives the key with HKDF-SHA256 from the commerce secret.
func NewCipher(commerceSecret string) Cipher {
	key, err := hkdf.Key(sha256.New, []byte(commerceSecret), nil, "folio-payment-credentials", 32)
	if err != nil {
		panic(err) // unreachable: 32 bytes is within the HKDF limit
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	return Cipher{aead: aead}
}

// Seal returns nonce || ciphertext. aad is "provider:mode".
func (c Cipher) Seal(aad string, plain []byte) ([]byte, error) {
	if c.aead == nil {
		return nil, ErrUnreadable
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return c.aead.Seal(nonce, nonce, plain, []byte(aad)), nil
}

// Open reverses Seal; any failure returns ErrUnreadable.
func (c Cipher) Open(aad string, sealed []byte) ([]byte, error) {
	if c.aead == nil {
		return nil, ErrUnreadable
	}
	n := c.aead.NonceSize()
	if len(sealed) < n+c.aead.Overhead() {
		return nil, ErrUnreadable
	}
	plain, err := c.aead.Open(nil, sealed[:n], sealed[n:], []byte(aad))
	if err != nil {
		return nil, ErrUnreadable
	}
	return plain, nil
}

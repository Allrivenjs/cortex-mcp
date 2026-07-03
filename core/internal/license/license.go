// Package license implements Cortex's signed-license format: Ed25519
// signatures over a JSON payload, so a license can be verified offline (no
// network required) by anyone holding the public key, but can only be
// minted by whoever holds the private key (the vendor).
package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Payload is what a license grants. ExpiresAt is a hard cutoff — the
// instance locks itself once past it, no network required.
type Payload struct {
	InstanceID string    `json:"instance_id"`
	Org        string    `json:"org"`
	Plan       string    `json:"plan"`
	ExpiresAt  time.Time `json:"expires_at"`
	Features   []string  `json:"features,omitempty"`
}

// File is a signed license: the payload plus an Ed25519 signature over its
// canonical JSON encoding. This is the format `cortex license sign` emits
// and CORTEX_LICENSE points to.
type File struct {
	Payload   Payload `json:"payload"`
	Signature string  `json:"signature"` // base64 standard encoding
}

var ErrInvalidSignature = errors.New("invalid license signature")

// GenerateKeypair creates a new Ed25519 keypair for the vendor. The private
// key must never leave the vendor's machine; the public key gets baked into
// deployed instances (CORTEX_LICENSE_PUBKEY or the binary's default).
func GenerateKeypair() (pubB64, privB64 string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(pub), base64.StdEncoding.EncodeToString(priv), nil
}

// Sign produces a signed License File from a payload and the vendor's
// base64-encoded private key.
func Sign(privB64 string, p Payload) (File, error) {
	priv, err := decodePriv(privB64)
	if err != nil {
		return File{}, err
	}
	body, err := json.Marshal(p)
	if err != nil {
		return File{}, err
	}
	sig := ed25519.Sign(priv, body)
	return File{Payload: p, Signature: base64.StdEncoding.EncodeToString(sig)}, nil
}

// Verify checks only the signature — it does NOT check expiry. Callers
// decide how to treat an expired-but-validly-signed license (see Manager).
func Verify(pubB64 string, f File) error {
	pub, err := decodePub(pubB64)
	if err != nil {
		return err
	}
	body, err := json.Marshal(f.Payload)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(f.Signature)
	if err != nil {
		return fmt.Errorf("decode signature: %w", err)
	}
	if !ed25519.Verify(pub, body, sig) {
		return ErrInvalidSignature
	}
	return nil
}

func decodePriv(b64 string) (ed25519.PrivateKey, error) {
	b, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("decode private key: %w", err)
	}
	if len(b) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("private key must be %d bytes, got %d", ed25519.PrivateKeySize, len(b))
	}
	return ed25519.PrivateKey(b), nil
}

func decodePub(b64 string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("decode public key: %w", err)
	}
	if len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("public key must be %d bytes, got %d", ed25519.PublicKeySize, len(b))
	}
	return ed25519.PublicKey(b), nil
}

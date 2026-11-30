// Package secret encrypts provider credentials at rest.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
)

// Binding identifies the connection entitled to decrypt a token.
type Binding struct {
	Tenant, Connection, Provider string
}

// Store encrypts and decrypts provider tokens.
type Store interface {
	EncryptToken(Binding, string) ([]byte, error)
	DecryptToken(Binding, []byte) (string, error)
}

// Keyring encrypts with the active key and reads historical key versions.
type Keyring struct {
	active uint32
	keys   map[uint32]cipher.AEAD
}

// New constructs an immutable AES-256-GCM keyring.
func New(active uint32, keys map[uint32][]byte) (*Keyring, error) {
	ring := &Keyring{active: active, keys: make(map[uint32]cipher.AEAD, len(keys))}
	for version, key := range keys {
		if version == 0 || len(key) != 32 {
			return nil, errors.New("invalid token encryption key")
		}
		aead, err := newAEAD(key)
		if err != nil {
			return nil, err
		}
		ring.keys[version] = aead
	}
	if ring.keys[active] == nil {
		return nil, errors.New("active token encryption key missing")
	}
	return ring, nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func associatedData(binding Binding, header []byte) ([]byte, error) {
	if binding.Tenant == "" || binding.Connection == "" || binding.Provider == "" {
		return nil, errors.New("incomplete token binding")
	}
	return json.Marshal(struct {
		Binding
		Header []byte
	}{binding, header})
}

// EncryptToken wraps a fresh data key and encrypts the token with it.
func (k *Keyring) EncryptToken(binding Binding, token string) ([]byte, error) {
	header := binary.BigEndian.AppendUint32(nil, k.active)
	aad, err := associatedData(binding, header)
	if err != nil {
		return nil, err
	}
	dek := make([]byte, 32)
	defer clear(dek)
	if _, err = rand.Read(dek); err != nil {
		return nil, err
	}
	payload, err := newAEAD(dek)
	if err != nil {
		return nil, err
	}
	envelope := k.keys[k.active].Seal(append([]byte(nil), header...), nil, dek, aad) //nolint:gosec // Random-nonce GCM generates the nonce and requires nil here.
	return payload.Seal(envelope, nil, []byte(token), aad), nil                      //nolint:gosec // Same random-nonce GCM contract.
}

// DecryptToken checks the bound connection and authenticates the envelope.
func (k *Keyring) DecryptToken(binding Binding, envelope []byte) (string, error) {
	if len(envelope) < 4 {
		return "", errors.New("invalid token envelope")
	}
	header := envelope[:4]
	wrapping := k.keys[binary.BigEndian.Uint32(header)]
	if wrapping == nil {
		return "", errors.New("unknown token key version")
	}
	boundary := 4 + 32 + wrapping.Overhead()
	if len(envelope) < boundary {
		return "", errors.New("invalid token envelope")
	}
	aad, err := associatedData(binding, header)
	if err != nil {
		return "", err
	}
	dek, err := wrapping.Open(nil, nil, envelope[4:boundary], aad)
	if err != nil {
		return "", err
	}
	defer clear(dek)
	payload, err := newAEAD(dek)
	if err != nil {
		return "", err
	}
	token, err := payload.Open(nil, nil, envelope[boundary:], aad)
	defer clear(token)
	return string(token), err
}

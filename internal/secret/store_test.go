package secret

import (
	"bytes"
	"testing"
)

func TestRotationAndBinding(t *testing.T) {
	keys := map[uint32][]byte{1: bytes.Repeat([]byte{1}, 32), 2: bytes.Repeat([]byte{2}, 32)}
	old, err := New(1, keys)
	if err != nil {
		t.Fatal(err)
	}
	current, err := New(2, keys)
	if err != nil {
		t.Fatal(err)
	}
	binding := Binding{"tenant", "connection", "shopify"}
	first, err := old.EncryptToken(binding, "token")
	if err != nil {
		t.Fatal(err)
	}
	second, err := old.EncryptToken(binding, "token")
	if err != nil || bytes.Equal(first, second) {
		t.Fatal("encryption must use fresh randomness")
	}
	if token, err := current.DecryptToken(binding, first); err != nil || token != "token" {
		t.Fatal("old key could not decrypt")
	}
	if _, err := current.DecryptToken(Binding{"other", "connection", "shopify"}, first); err == nil {
		t.Fatal("wrong tenant accepted")
	}
	first[len(first)-1] ^= 1
	if _, err := current.DecryptToken(binding, first); err == nil {
		t.Fatal("tampering accepted")
	}
	fresh, err := current.EncryptToken(binding, "token")
	if err != nil {
		t.Fatal(err)
	}
	retired, err := New(1, map[uint32][]byte{1: keys[1]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := retired.DecryptToken(binding, fresh); err == nil {
		t.Fatal("unknown key accepted")
	}
}

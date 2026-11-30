package shopify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"testing"
)

func TestVerifyWebhookUsesExactBody(t *testing.T) {
	secret := []byte("test secret")
	body := []byte(`{"id":1}`)
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(body)
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if !VerifyWebhook(body, signature, secret) {
		t.Fatal("valid signature rejected")
	}
	if VerifyWebhook([]byte(`{"id": 1}`), signature, secret) || VerifyWebhook(body, "?", secret) || VerifyWebhook(body, signature, nil) {
		t.Fatal("invalid signature accepted")
	}
}

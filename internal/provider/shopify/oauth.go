// Package shopify implements the Shopify provider protocol.
package shopify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"regexp"
)

var shopDomain = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.myshopify\.com$`)

// AuthorizationURL creates the merchant consent URL for the read-only integration.
func AuthorizationURL(shop, clientID, callback, state string) (string, error) {
	if !shopDomain.MatchString(shop) || clientID == "" || state == "" {
		return "", errors.New("invalid Shopify authorization request")
	}
	redirect, err := url.Parse(callback)
	if err != nil || redirect.Scheme != "https" || redirect.Hostname() == "" || redirect.User != nil || redirect.Fragment != "" {
		return "", errors.New("invalid Shopify callback URL")
	}
	params := url.Values{"client_id": {clientID}, "redirect_uri": {callback}, "state": {state}, "scope": {"read_products,read_orders"}}
	return (&url.URL{Scheme: "https", Host: shop, Path: "/admin/oauth/authorize", RawQuery: params.Encode()}).String(), nil
}

// VerifyCallback verifies the signed Shopify query. The caller must consume the
// browser-bound state before exchanging the returned authorization code.
func VerifyCallback(query url.Values, secret []byte) error {
	invalid := errors.New("invalid Shopify callback")
	if len(secret) == 0 || !shopDomain.MatchString(query.Get("shop")) || query.Get("state") == "" || query.Get("code") == "" || query.Get("timestamp") == "" {
		return invalid
	}
	signature, err := hex.DecodeString(query.Get("hmac"))
	if err != nil || len(signature) != sha256.Size {
		return invalid
	}
	params := make(url.Values, len(query))
	for key, values := range query {
		if len(values) != 1 {
			return invalid
		}
		if key != "hmac" {
			params[key] = values
		}
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(params.Encode()))
	if !hmac.Equal(signature, mac.Sum(nil)) {
		return invalid
	}
	return nil
}

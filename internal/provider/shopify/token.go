package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OfflineToken contains expiring Shopify credentials and lifetimes in seconds.
type OfflineToken struct {
	AccessToken           string `json:"access_token"`
	RefreshToken          string `json:"refresh_token"`
	Scope                 string `json:"scope"`
	ExpiresIn             int64  `json:"expires_in"`
	RefreshTokenExpiresIn int64  `json:"refresh_token_expires_in"`
}

// ExchangeCode exchanges an authorization code after the caller verifies and consumes state.
func ExchangeCode(ctx context.Context, client *http.Client, shop, clientID, clientSecret, code string) (OfflineToken, error) {
	if code == "" {
		return OfflineToken{}, errors.New("missing Shopify authorization code")
	}
	return requestToken(ctx, client, shop, clientID, clientSecret, url.Values{"code": {code}, "expiring": {"1"}})
}

// RefreshOfflineToken exchanges an expiring offline refresh token for new credentials.
func RefreshOfflineToken(ctx context.Context, client *http.Client, shop, clientID, clientSecret, refreshToken string) (OfflineToken, error) {
	if refreshToken == "" {
		return OfflineToken{}, errors.New("missing Shopify refresh token")
	}
	return requestToken(ctx, client, shop, clientID, clientSecret, url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {refreshToken},
	})
}

func requestToken(ctx context.Context, client *http.Client, shop, clientID, clientSecret string, form url.Values) (OfflineToken, error) {
	if !shopDomain.MatchString(shop) || clientID == "" || clientSecret == "" {
		return OfflineToken{}, errors.New("invalid Shopify token request")
	}
	safeClient := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if client != nil {
		safeClient.Transport = client.Transport
	}
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	endpoint := url.URL{Scheme: "https", Host: shop, Path: "/admin/oauth/access_token"}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return OfflineToken{}, errors.New("could not create Shopify token request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := safeClient.Do(req)
	if err != nil {
		return OfflineToken{}, errors.New("token exchange request to Shopify failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return OfflineToken{}, errors.New("token exchange rejected by Shopify")
	}
	const maxBody = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	var token OfflineToken
	if err != nil || len(raw) > maxBody || json.Unmarshal(raw, &token) != nil || token.AccessToken == "" || token.RefreshToken == "" || token.ExpiresIn <= 0 || token.RefreshTokenExpiresIn <= 0 {
		return OfflineToken{}, errors.New("invalid Shopify token response")
	}
	return token, nil
}

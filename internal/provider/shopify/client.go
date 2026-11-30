package shopify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

var versionPattern = regexp.MustCompile(`^[0-9]{4}-(01|04|07|10)$`)

// GraphQL sends one Admin API query and decodes its data.
func GraphQL(ctx context.Context, client *http.Client, shop, version, token, query string, variables map[string]any, result any) error {
	if !shopDomain.MatchString(shop) || !versionPattern.MatchString(version) || token == "" {
		return errors.New("invalid Shopify client configuration")
	}
	body, err := json.Marshal(struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}{query, variables})
	if err != nil {
		return err
	}
	u := url.URL{Scheme: "https", Host: shop, Path: "/admin/api/" + version + "/graphql.json"}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Shopify-Access-Token", token)
	safeClient := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if client != nil {
		safeClient.Transport = client.Transport
	}
	resp, err := safeClient.Do(req)
	if err != nil {
		return errors.New("request to Shopify failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		return ErrThrottled
	}
	if resp.StatusCode != http.StatusOK {
		return errors.New("unexpected Shopify response status")
	}
	const maxBody = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(raw) > maxBody {
		return errors.New("could not read Shopify response")
	}
	var envelope struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Extensions struct {
				Code string `json:"code"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	if err = json.Unmarshal(raw, &envelope); err != nil {
		return errors.New("invalid Shopify response")
	}
	for _, issue := range envelope.Errors {
		if issue.Extensions.Code == "THROTTLED" {
			return ErrThrottled
		}
	}
	if len(envelope.Errors) > 0 || len(envelope.Data) == 0 || bytes.Equal(envelope.Data, []byte("null")) {
		return errors.New("query did not return successful Shopify data")
	}
	return json.Unmarshal(envelope.Data, result)
}

// ErrThrottled identifies a retryable Shopify quota response.
var ErrThrottled = errors.New("request throttled by Shopify")

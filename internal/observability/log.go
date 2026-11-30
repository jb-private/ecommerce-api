// Package observability provides structured service logging.
package observability

import (
	"encoding/json"
	"io"
	"log/slog"
	"strings"
)

// NewLogger masks sensitive fields in structured JSON logs.
func NewLogger(out io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{ReplaceAttr: redactAttribute}))
}

func sensitive(key string) bool {
	key = strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(key))
	switch key {
	case "accesstoken", "refreshtoken", "authorization", "clientsecret", "email", "phone", "phonenumber", "xshopifyaccesstoken":
		return true
	}
	return false
}

func redactAttribute(_ []string, attr slog.Attr) slog.Attr {
	if sensitive(attr.Key) {
		return slog.String(attr.Key, "[REDACTED]")
	}
	if attr.Value.Kind() != slog.KindAny {
		return attr
	}
	raw, err := json.Marshal(attr.Value.Any())
	if err != nil {
		return slog.String(attr.Key, "[REDACTED]")
	}
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return slog.String(attr.Key, "[REDACTED]")
	}
	redactJSON(value)
	return slog.Any(attr.Key, value)
}

func redactJSON(value any) {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if sensitive(key) {
				v[key] = "[REDACTED]"
			} else {
				redactJSON(item)
			}
		}
	case []any:
		for _, item := range v {
			redactJSON(item)
		}
	}
}

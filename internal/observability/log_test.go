package observability

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestLoggerRedactsNestedCredentials(t *testing.T) {
	var output bytes.Buffer
	NewLogger(&output).With("Authorization", "sentinel-header").Info("sync",
		slog.Group("provider", slog.String("access_token", "sentinel-token")),
		slog.Any("payload", map[string]any{"items": []any{map[string]any{"email": "sentinel-email", "status": "active"}}}))
	if strings.Contains(output.String(), "sentinel-") || !strings.Contains(output.String(), "active") {
		t.Fatal("log did not preserve safe fields while masking sensitive fields")
	}
}

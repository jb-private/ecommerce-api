package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jb-private/ecommerce-api/internal/commerce"
)

func TestWriteErrorHidesInternalCause(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(
		contextWithRequestID(t.Context(), "req-123"), http.MethodGet, "/", nil,
	)
	err := &commerce.Error{
		Code: commerce.CodeProviderUnavailable, Message: "외부 서비스에 연결할 수 없습니다.",
		Retryable: true, Cause: errors.New("secret upstream detail"),
	}

	WriteError(recorder, request, err)

	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadGateway)
	}
	var response map[string]map[string]any
	if decodeErr := json.Unmarshal(recorder.Body.Bytes(), &response); decodeErr != nil {
		t.Fatalf("decode response: %v", decodeErr)
	}
	if response["error"]["request_id"] != "req-123" {
		t.Fatalf("request_id = %v", response["error"]["request_id"])
	}
	if strings.Contains(recorder.Body.String(), "secret upstream detail") {
		t.Fatal("internal cause leaked")
	}
}

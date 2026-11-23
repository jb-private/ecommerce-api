package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jb-private/ecommerce-api/internal/commerce"
)

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code      commerce.ErrorCode `json:"code"`
	Message   string             `json:"message"`
	Retryable bool               `json:"retryable"`
	RequestID string             `json:"request_id,omitempty"`
}

// WriteError writes a sanitized stable JSON error response.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	appErr := new(commerce.Error)
	if !errors.As(err, &appErr) {
		appErr = &commerce.Error{Code: commerce.CodeInternal, Message: "내부 오류가 발생했습니다."}
	}
	status := statusForCode(appErr.Code)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorEnvelope{Error: errorBody{
		Code:      appErr.Code,
		Message:   appErr.Message,
		Retryable: appErr.Retryable,
		RequestID: RequestIDFromContext(r.Context()),
	}})
}

func statusForCode(code commerce.ErrorCode) int {
	switch code {
	case commerce.CodeInvalidRequest:
		return http.StatusBadRequest
	case commerce.CodeUnauthorized, commerce.CodeProviderUnauthorized:
		return http.StatusUnauthorized
	case commerce.CodeForbidden, commerce.CodeCapabilityDisabled, commerce.CodeCapabilityUnavailable:
		return http.StatusForbidden
	case commerce.CodeConnectionNotFound, commerce.CodeResourceNotFound:
		return http.StatusNotFound
	case commerce.CodeSyncAlreadyRunning:
		return http.StatusConflict
	case commerce.CodeProviderRateLimited:
		return http.StatusTooManyRequests
	case commerce.CodeProviderUnavailable:
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}

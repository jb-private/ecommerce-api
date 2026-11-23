package provider

import (
	"errors"
	"testing"

	"github.com/jb-private/ecommerce-api/internal/commerce"
)

type testAdapter struct{}

func TestRegistryResolvesEnabledAvailableCapability(t *testing.T) {
	registry := NewRegistry(map[string]any{"shopify": testAdapter{}})
	adapter, err := registry.Resolve("shopify", commerce.ProductRead, commerce.CapabilityState{Enabled: true, Available: true})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if _, ok := adapter.(testAdapter); !ok {
		t.Fatalf("adapter type = %T", adapter)
	}
}

func TestRegistryRejectsDisabledCapability(t *testing.T) {
	registry := NewRegistry(map[string]any{"shopify": testAdapter{}})
	_, err := registry.Resolve("shopify", commerce.ProductRead, commerce.CapabilityState{Available: true})
	assertCommerceCode(t, err, commerce.CodeCapabilityDisabled)
}

func TestRegistryRejectsUnavailableCapability(t *testing.T) {
	registry := NewRegistry(map[string]any{"shopify": testAdapter{}})
	_, err := registry.Resolve("shopify", commerce.OrderRead, commerce.CapabilityState{Enabled: true, UnavailableReason: "missing scope"})
	assertCommerceCode(t, err, commerce.CodeCapabilityUnavailable)
}

func TestRegistryRejectsUnknownProvider(t *testing.T) {
	registry := NewRegistry(nil)
	_, err := registry.Resolve("unknown", commerce.ProductSearch, commerce.CapabilityState{Enabled: true, Available: true})
	assertCommerceCode(t, err, commerce.CodeInternal)
}

func assertCommerceCode(t *testing.T, err error, code commerce.ErrorCode) {
	t.Helper()
	var appErr *commerce.Error
	if !errors.As(err, &appErr) || appErr.Code != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
}

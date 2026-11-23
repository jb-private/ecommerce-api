// Package provider registers commerce platform adapters.
package provider

import "github.com/jb-private/ecommerce-api/internal/commerce"

// Registry resolves configured provider adapters after capability checks.
type Registry struct {
	adapters map[string]any
}

// NewRegistry creates an immutable adapter registry.
func NewRegistry(adapters map[string]any) *Registry {
	copyOfAdapters := make(map[string]any, len(adapters))
	for name, adapter := range adapters {
		copyOfAdapters[name] = adapter
	}
	return &Registry{adapters: copyOfAdapters}
}

// Resolve returns an adapter only when the tenant capability is usable.
func (r *Registry) Resolve(provider string, capability commerce.Capability, state commerce.CapabilityState) (any, error) {
	if !state.Enabled {
		return nil, &commerce.Error{Code: commerce.CodeCapabilityDisabled, Message: string(capability) + " 기능이 비활성화되었습니다."}
	}
	if !state.Available {
		return nil, &commerce.Error{Code: commerce.CodeCapabilityUnavailable, Message: string(capability) + " 기능을 사용할 수 없습니다."}
	}
	adapter, ok := r.adapters[provider]
	if !ok {
		return nil, &commerce.Error{Code: commerce.CodeInternal, Message: "provider adapter가 등록되지 않았습니다."}
	}
	return adapter, nil
}

package commerce

// Capability identifies one independently enabled provider feature.
type Capability string

// Supported phase-one capabilities.
const (
	ProductRead   Capability = "product.read"
	ProductSearch Capability = "product.search"
	OrderRead     Capability = "order.read"
)

// CapabilityState records tenant configuration and provider availability.
type CapabilityState struct {
	Enabled           bool
	Available         bool
	UnavailableReason string
}

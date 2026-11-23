package commerce

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Connection is one tenant-owned provider installation.
type Connection struct {
	ID             uuid.UUID
	TenantID       uuid.UUID
	Provider       string
	ExternalShopID string
	ShopDomain     string
	Status         string
	GrantedScopes  []string
}

// Product is a provider-neutral product read model.
type Product struct {
	ID                uuid.UUID
	TenantID          uuid.UUID
	ConnectionID      uuid.UUID
	ExternalID        string
	Title             string
	Status            string
	Vendor            string
	ProductType       string
	Handle            string
	PublishedAt       *time.Time
	ProviderUpdatedAt time.Time
	SyncedAt          time.Time
	DeletedAt         *time.Time
	Variants          []Variant
	RawPayload        json.RawMessage
}

// Variant is a provider-neutral product variant.
type Variant struct {
	ID                uuid.UUID
	ExternalID        string
	SKU               string
	Barcode           string
	Price             decimal.Decimal
	CompareAtPrice    *decimal.Decimal
	InventoryQuantity *int64
	RawPayload        json.RawMessage
}

// Order is a provider-neutral order read model.
type Order struct {
	ID                uuid.UUID
	TenantID          uuid.UUID
	ConnectionID      uuid.UUID
	ExternalID        string
	OrderNumber       string
	Status            string
	FinancialStatus   string
	FulfillmentStatus string
	Currency          string
	Subtotal          decimal.Decimal
	DiscountTotal     decimal.Decimal
	TaxTotal          decimal.Decimal
	ShippingTotal     decimal.Decimal
	Total             decimal.Decimal
	OrderedAt         time.Time
	ProviderUpdatedAt time.Time
	SyncedAt          time.Time
	DeletedAt         *time.Time
	Items             []OrderItem
	RawPayload        json.RawMessage
}

// OrderItem is one normalized order line.
type OrderItem struct {
	ID                uuid.UUID
	ExternalID        string
	ProductExternalID string
	VariantExternalID string
	SKU               string
	Title             string
	Quantity          int64
	UnitPrice         decimal.Decimal
	TotalPrice        decimal.Decimal
}

// Page is a stable cursor page.
type Page[T any] struct {
	Items      []T
	NextCursor string
}

// ProductQuery selects a local product page.
type ProductQuery struct {
	ConnectionID uuid.UUID
	Search       string
	Cursor       string
	Limit        int
}

// OrderQuery selects a local order page.
type OrderQuery struct {
	ConnectionID uuid.UUID
	Cursor       string
	Limit        int
}

package shopify

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jb-private/ecommerce-api/internal/commerce"
	"github.com/shopspring/decimal"
)

// Catalog reads complete product snapshots for a Shopify connection.
type Catalog struct {
	HTTP                 *http.Client
	Shop, Version, Token string
}

type pageInfo struct {
	HasNextPage bool
	EndCursor   string
}

type productNode struct {
	ID, Title, Status, Vendor, ProductType, Handle string
	PublishedAt                                    *time.Time
	UpdatedAt                                      time.Time
}

const productFields = "id title status vendor productType handle publishedAt updatedAt"

// Page reads a product page and all variants before returning any snapshots.
func (c Catalog) Page(ctx context.Context, connection commerce.Connection, cursor string) (commerce.Page[commerce.Product], error) {
	var result struct {
		Products struct {
			Nodes    []productNode
			PageInfo pageInfo
		}
	}
	const query = `query Catalog($after:String){products(first:25,after:$after){nodes{` + productFields + `} pageInfo{hasNextPage endCursor}}}`
	if err := GraphQL(ctx, c.HTTP, c.Shop, c.Version, c.Token, query, map[string]any{"after": optionalCursor(cursor)}, &result); err != nil {
		return commerce.Page[commerce.Product]{}, err
	}
	next, err := nextPage(result.Products.PageInfo, cursor)
	if err != nil {
		return commerce.Page[commerce.Product]{}, err
	}
	page := commerce.Page[commerce.Product]{Items: make([]commerce.Product, 0, len(result.Products.Nodes)), NextCursor: next}
	for _, n := range result.Products.Nodes {
		if n.ID == "" || n.UpdatedAt.IsZero() {
			return commerce.Page[commerce.Product]{}, errors.New("invalid Shopify product snapshot")
		}
		variants, err := c.variants(ctx, n.ID)
		if err != nil {
			return commerce.Page[commerce.Product]{}, err
		}
		page.Items = append(page.Items, commerce.Product{TenantID: connection.TenantID, ConnectionID: connection.ID,
			ExternalID: n.ID, Title: n.Title, Status: n.Status, Vendor: n.Vendor, ProductType: n.ProductType, Handle: n.Handle,
			PublishedAt: n.PublishedAt, ProviderUpdatedAt: n.UpdatedAt, SyncedAt: time.Now().UTC(), Variants: variants})
	}
	return page, nil
}

func (c Catalog) variants(ctx context.Context, id string) ([]commerce.Variant, error) {
	const query = `query Variants($id:ID!,$after:String){product(id:$id){variants(first:100,after:$after){
  nodes{id sku barcode price compareAtPrice inventoryQuantity} pageInfo{hasNextPage endCursor}}}}`
	items := make([]commerce.Variant, 0)
	seen := make(map[string]bool)
	cursor := ""
	for {
		var result struct {
			Product *struct {
				Variants struct {
					Nodes []struct {
						ID, SKU, Barcode  string
						Price             decimal.Decimal
						CompareAtPrice    *decimal.Decimal
						InventoryQuantity *int64
					}
					PageInfo pageInfo
				}
			}
		}
		if err := GraphQL(ctx, c.HTTP, c.Shop, c.Version, c.Token, query, map[string]any{"id": id, "after": optionalCursor(cursor)}, &result); err != nil {
			return nil, err
		}
		if result.Product == nil {
			return nil, errors.New("product disappeared from Shopify during sync")
		}
		for _, n := range result.Product.Variants.Nodes {
			if n.ID == "" {
				return nil, errors.New("invalid Shopify variant ID")
			}
			items = append(items, commerce.Variant{ExternalID: n.ID, SKU: n.SKU, Barcode: n.Barcode, Price: n.Price, CompareAtPrice: n.CompareAtPrice, InventoryQuantity: n.InventoryQuantity})
		}
		next, err := nextPage(result.Product.Variants.PageInfo, cursor)
		if err != nil {
			return nil, err
		}
		if next == "" {
			return items, nil
		}
		if seen[next] {
			return nil, errors.New("repeated Shopify variant cursor")
		}
		seen[next] = true
		cursor = next
	}
}

func optionalCursor(cursor string) any {
	if cursor == "" {
		return nil
	}
	return cursor
}

func nextPage(page pageInfo, current string) (string, error) {
	if !page.HasNextPage {
		return "", nil
	}
	if page.EndCursor == "" || page.EndCursor == current {
		return "", errors.New("invalid Shopify page cursor")
	}
	return page.EndCursor, nil
}

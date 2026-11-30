package shopify

import (
	"context"
	"errors"
	"time"

	"github.com/jb-private/ecommerce-api/internal/commerce"
	"github.com/shopspring/decimal"
)

type orderMoney struct {
	ShopMoney struct {
		Amount       decimal.Decimal
		CurrencyCode string
	}
}

type orderNode struct {
	ID, Name, DisplayFinancialStatus, DisplayFulfillmentStatus                                                           string
	CreatedAt, UpdatedAt                                                                                                 time.Time
	CancelledAt, ClosedAt                                                                                                *time.Time
	CurrentSubtotalPriceSet, CurrentTotalDiscountsSet, CurrentTotalTaxSet, CurrentShippingPriceSet, CurrentTotalPriceSet orderMoney
}

// OrdersPage fetches a page of orders with complete line item snapshots.
func (c Catalog) OrdersPage(ctx context.Context, connection commerce.Connection, cursor string) (commerce.Page[commerce.Order], error) {
	const money = "{shopMoney{amount currencyCode}}"
	const query = `query Orders($after:String){orders(first:25,after:$after,sortKey:CREATED_AT){nodes{
 id name createdAt updatedAt cancelledAt closedAt displayFinancialStatus displayFulfillmentStatus
 currentSubtotalPriceSet` + money + ` currentTotalDiscountsSet` + money + ` currentTotalTaxSet` + money +
		` currentShippingPriceSet` + money + ` currentTotalPriceSet` + money + `
 } pageInfo{hasNextPage endCursor}}}`
	var result struct {
		Orders struct {
			Nodes    []orderNode
			PageInfo pageInfo
		}
	}
	if err := GraphQL(ctx, c.HTTP, c.Shop, c.Version, c.Token, query, map[string]any{"after": optionalCursor(cursor)}, &result); err != nil {
		return commerce.Page[commerce.Order]{}, err
	}
	next, err := nextPage(result.Orders.PageInfo, cursor)
	if err != nil {
		return commerce.Page[commerce.Order]{}, err
	}
	page := commerce.Page[commerce.Order]{Items: make([]commerce.Order, 0, len(result.Orders.Nodes)), NextCursor: next}
	for _, n := range result.Orders.Nodes {
		currency := n.CurrentTotalPriceSet.ShopMoney.CurrencyCode
		if n.ID == "" || n.CreatedAt.IsZero() || n.UpdatedAt.IsZero() || len(currency) != 3 {
			return commerce.Page[commerce.Order]{}, errors.New("invalid Shopify order snapshot")
		}
		for _, m := range []orderMoney{n.CurrentSubtotalPriceSet, n.CurrentTotalDiscountsSet, n.CurrentTotalTaxSet, n.CurrentShippingPriceSet} {
			if m.ShopMoney.CurrencyCode != currency {
				return commerce.Page[commerce.Order]{}, errors.New("inconsistent Shopify order currency")
			}
		}
		items, err := c.orderItems(ctx, n.ID, currency)
		if err != nil {
			return commerce.Page[commerce.Order]{}, err
		}
		status := "open"
		if n.CancelledAt != nil {
			status = "cancelled"
		} else if n.ClosedAt != nil {
			status = "closed"
		}
		page.Items = append(page.Items, commerce.Order{TenantID: connection.TenantID, ConnectionID: connection.ID, ExternalID: n.ID, OrderNumber: n.Name,
			Status: status, FinancialStatus: n.DisplayFinancialStatus, FulfillmentStatus: n.DisplayFulfillmentStatus, Currency: currency,
			Subtotal: n.CurrentSubtotalPriceSet.ShopMoney.Amount, DiscountTotal: n.CurrentTotalDiscountsSet.ShopMoney.Amount,
			TaxTotal: n.CurrentTotalTaxSet.ShopMoney.Amount, ShippingTotal: n.CurrentShippingPriceSet.ShopMoney.Amount, Total: n.CurrentTotalPriceSet.ShopMoney.Amount,
			OrderedAt: n.CreatedAt, ProviderUpdatedAt: n.UpdatedAt, SyncedAt: time.Now().UTC(), Items: items})
	}
	return page, nil
}

func (c Catalog) orderItems(ctx context.Context, id, currency string) ([]commerce.OrderItem, error) {
	const query = `query OrderItems($id:ID!,$after:String){order(id:$id){lineItems(first:100,after:$after){
 nodes{id sku title quantity product{id} variant{id} originalUnitPriceSet{shopMoney{amount currencyCode}} discountedTotalSet{shopMoney{amount currencyCode}}}
 pageInfo{hasNextPage endCursor}}}}`
	items := make([]commerce.OrderItem, 0)
	seen := make(map[string]bool)
	cursor := ""
	for {
		var result struct {
			Order *struct {
				LineItems struct {
					Nodes []struct {
						ID, SKU, Title                           string
						Quantity                                 int64
						Product, Variant                         struct{ ID string }
						OriginalUnitPriceSet, DiscountedTotalSet orderMoney
					}
					PageInfo pageInfo
				}
			}
		}
		if err := GraphQL(ctx, c.HTTP, c.Shop, c.Version, c.Token, query, map[string]any{"id": id, "after": optionalCursor(cursor)}, &result); err != nil {
			return nil, err
		}
		if result.Order == nil {
			return nil, errors.New("order disappeared from Shopify during sync")
		}
		for _, n := range result.Order.LineItems.Nodes {
			unit, total := n.OriginalUnitPriceSet.ShopMoney, n.DiscountedTotalSet.ShopMoney
			if n.ID == "" || n.Quantity <= 0 || unit.CurrencyCode != currency || total.CurrencyCode != currency {
				return nil, errors.New("invalid Shopify order line item")
			}
			items = append(items, commerce.OrderItem{ExternalID: n.ID, ProductExternalID: n.Product.ID, VariantExternalID: n.Variant.ID, SKU: n.SKU, Title: n.Title, Quantity: n.Quantity, UnitPrice: unit.Amount, TotalPrice: total.Amount})
		}
		next, err := nextPage(result.Order.LineItems.PageInfo, cursor)
		if err != nil {
			return nil, err
		}
		if next == "" {
			return items, nil
		}
		if seen[next] {
			return nil, errors.New("repeated Shopify order line cursor")
		}
		seen[next] = true
		cursor = next
	}
}

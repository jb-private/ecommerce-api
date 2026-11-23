package commerce

import "context"

// ProductReader fetches one canonical product from a provider.
type ProductReader interface {
	GetProduct(context.Context, string) (Product, error)
}

// ProductSearcher fetches a provider product page.
type ProductSearcher interface {
	SearchProducts(context.Context, ProductQuery) (Page[Product], error)
}

// OrderReader fetches provider orders.
type OrderReader interface {
	GetOrder(context.Context, string) (Order, error)
	ListOrders(context.Context, OrderQuery) (Page[Order], error)
}

package postgres

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jb-private/ecommerce-api/internal/commerce"
)

// CatalogRepository stores and queries normalized products.
type CatalogRepository struct{ db *DB }

// NewCatalogRepository creates a PostgreSQL catalog repository.
func NewCatalogRepository(db *DB) *CatalogRepository { return &CatalogRepository{db: db} }

// Upsert writes a product only when its provider timestamp is not older.
func (r *CatalogRepository) Upsert(ctx context.Context, product commerce.Product) error {
	return r.db.WithinTenant(ctx, product.TenantID, func(ctx context.Context, q Querier) error {
		raw := product.RawPayload
		if len(raw) == 0 {
			raw = json.RawMessage(`{}`)
		}
		var productID uuid.UUID
		err := q.QueryRow(ctx, `INSERT INTO products
            (tenant_id,connection_id,external_id,title,status,vendor,product_type,handle,published_at,provider_updated_at,synced_at,deleted_at,raw_payload)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
            ON CONFLICT (tenant_id,connection_id,external_id) DO UPDATE SET
              title=EXCLUDED.title,status=EXCLUDED.status,vendor=EXCLUDED.vendor,product_type=EXCLUDED.product_type,
              handle=EXCLUDED.handle,published_at=EXCLUDED.published_at,provider_updated_at=EXCLUDED.provider_updated_at,
              synced_at=EXCLUDED.synced_at,deleted_at=EXCLUDED.deleted_at,raw_payload=EXCLUDED.raw_payload,updated_at=now()
            WHERE EXCLUDED.provider_updated_at >= products.provider_updated_at
            RETURNING id`, product.TenantID, product.ConnectionID, product.ExternalID, product.Title, product.Status,
			product.Vendor, product.ProductType, product.Handle, product.PublishedAt, product.ProviderUpdatedAt,
			product.SyncedAt, product.DeletedAt, raw).Scan(&productID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err = q.Exec(ctx, `DELETE FROM product_variants WHERE product_id=$1`, productID); err != nil {
			return err
		}
		for _, variant := range product.Variants {
			variantRaw := variant.RawPayload
			if len(variantRaw) == 0 {
				variantRaw = json.RawMessage(`{}`)
			}
			if _, err = q.Exec(ctx, `INSERT INTO product_variants
                (tenant_id,product_id,external_id,sku,barcode,price,compare_at_price,inventory_quantity,raw_payload)
                VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, product.TenantID, productID, variant.ExternalID,
				variant.SKU, variant.Barcode, variant.Price.String(), variant.CompareAtPrice, variant.InventoryQuantity, variantRaw); err != nil {
				return err
			}
		}
		return nil
	})
}

// GetByExternalID returns one non-deleted product in the tenant.
func (r *CatalogRepository) GetByExternalID(ctx context.Context, tenantID, connectionID uuid.UUID, externalID string) (commerce.Product, error) {
	return r.getOne(ctx, tenantID, "connection_id=$1 AND external_id=$2", connectionID, externalID)
}

// Get returns one non-deleted product and its variants by local ID.
func (r *CatalogRepository) Get(ctx context.Context, tenantID, id uuid.UUID) (commerce.Product, error) {
	return r.getOne(ctx, tenantID, "id=$1", id)
}

func (r *CatalogRepository) getOne(ctx context.Context, tenantID uuid.UUID, predicate string, args ...any) (commerce.Product, error) {
	var product commerce.Product
	err := r.db.WithinTenant(ctx, tenantID, func(ctx context.Context, q Querier) error {
		if err := scanProduct(q.QueryRow(ctx, `SELECT id,tenant_id,connection_id,external_id,title,status,
            coalesce(vendor,''),coalesce(product_type,''),coalesce(handle,''),published_at,provider_updated_at,synced_at,deleted_at,raw_payload
            FROM products WHERE `+predicate+` AND deleted_at IS NULL`, args...), &product); err != nil {
			return err
		}
		rows, err := q.Query(ctx, `SELECT id,external_id,coalesce(sku,''),coalesce(barcode,''),price,compare_at_price,inventory_quantity
		 FROM product_variants WHERE product_id=$1 ORDER BY external_id`, product.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v commerce.Variant
			if err = rows.Scan(&v.ID, &v.ExternalID, &v.SKU, &v.Barcode, &v.Price, &v.CompareAtPrice, &v.InventoryQuantity); err != nil {
				return err
			}
			product.Variants = append(product.Variants, v)
		}
		return rows.Err()
	})
	return product, err
}

// List returns a keyset-paginated local product page.
func (r *CatalogRepository) List(ctx context.Context, tenantID uuid.UUID, query commerce.ProductQuery) (commerce.Page[commerce.Product], error) {
	limit := query.Limit
	if limit < 1 || limit > 250 {
		return commerce.Page[commerce.Product]{}, fmt.Errorf("limit must be between 1 and 250")
	}
	cursorTitle, cursorID, hasCursor, err := decodeProductCursor(query.Cursor)
	if err != nil {
		return commerce.Page[commerce.Product]{}, err
	}
	page := commerce.Page[commerce.Product]{}
	err = r.db.WithinTenant(ctx, tenantID, func(ctx context.Context, q Querier) error {
		rows, queryErr := q.Query(ctx, `SELECT p.id,p.tenant_id,p.connection_id,p.external_id,p.title,p.status,
            coalesce(p.vendor,''),coalesce(p.product_type,''),coalesce(p.handle,''),p.published_at,p.provider_updated_at,p.synced_at,p.deleted_at,p.raw_payload
            FROM products p WHERE p.connection_id=$1 AND p.deleted_at IS NULL
              AND ($2='' OR lower(p.title) LIKE '%'||lower($2)||'%' OR EXISTS
                (SELECT 1 FROM product_variants v WHERE v.product_id=p.id AND lower(v.sku) LIKE '%'||lower($2)||'%'))
              AND (NOT $3 OR (lower(p.title),p.id) > ($4,$5))
            ORDER BY lower(p.title),p.id LIMIT $6`, query.ConnectionID, query.Search, hasCursor, cursorTitle, cursorID, limit+1)
		if queryErr != nil {
			return queryErr
		}
		defer rows.Close()
		for rows.Next() {
			var product commerce.Product
			if scanErr := scanProduct(rows, &product); scanErr != nil {
				return scanErr
			}
			page.Items = append(page.Items, product)
		}
		return rows.Err()
	})
	if err != nil {
		return commerce.Page[commerce.Product]{}, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		last := page.Items[len(page.Items)-1]
		page.NextCursor = encodeProductCursor(strings.ToLower(last.Title), last.ID)
	}
	return page, nil
}

type rowScanner interface{ Scan(...any) error }

func scanProduct(row rowScanner, product *commerce.Product) error {
	return row.Scan(&product.ID, &product.TenantID, &product.ConnectionID, &product.ExternalID, &product.Title, &product.Status,
		&product.Vendor, &product.ProductType, &product.Handle, &product.PublishedAt, &product.ProviderUpdatedAt, &product.SyncedAt, &product.DeletedAt, &product.RawPayload)
}

type productCursor struct {
	Title string    `json:"t"`
	ID    uuid.UUID `json:"i"`
}

func encodeProductCursor(title string, id uuid.UUID) string {
	encoded, _ := json.Marshal(productCursor{Title: title, ID: id})
	return base64.RawURLEncoding.EncodeToString(encoded)
}

func decodeProductCursor(raw string) (string, uuid.UUID, bool, error) {
	if raw == "" {
		return "", uuid.Nil, false, nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return "", uuid.Nil, false, fmt.Errorf("invalid cursor: %w", err)
	}
	var cursor productCursor
	if err = json.Unmarshal(decoded, &cursor); err != nil || cursor.ID == uuid.Nil {
		return "", uuid.Nil, false, fmt.Errorf("invalid cursor")
	}
	return cursor.Title, cursor.ID, true, nil
}

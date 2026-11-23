-- +goose Up
CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'ecommerce_app') THEN
        CREATE ROLE ecommerce_app NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
    END IF;
END
$$;
-- +goose StatementEnd

CREATE TABLE tenants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active', 'suspended', 'deleted')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE commerce_connections (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    provider TEXT NOT NULL,
    external_shop_id TEXT NOT NULL,
    shop_domain TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'active', 'degraded', 'error', 'revoked')),
    granted_scopes TEXT[] NOT NULL DEFAULT '{}',
    access_token_ciphertext BYTEA,
    token_key_version INTEGER,
    installed_at TIMESTAMPTZ,
    disconnected_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, provider, external_shop_id)
);

CREATE TABLE provider_capabilities (
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    connection_id UUID NOT NULL REFERENCES commerce_connections(id) ON DELETE CASCADE,
    capability TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT false,
    available BOOLEAN NOT NULL DEFAULT false,
    unavailable_reason TEXT,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, connection_id, capability)
);

CREATE TABLE products (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    connection_id UUID NOT NULL REFERENCES commerce_connections(id) ON DELETE CASCADE,
    external_id TEXT NOT NULL,
    title TEXT NOT NULL,
    status TEXT NOT NULL,
    vendor TEXT,
    product_type TEXT,
    handle TEXT,
    published_at TIMESTAMPTZ,
    provider_updated_at TIMESTAMPTZ NOT NULL,
    synced_at TIMESTAMPTZ NOT NULL,
    deleted_at TIMESTAMPTZ,
    raw_payload JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, connection_id, external_id)
);

CREATE INDEX products_search_idx ON products (tenant_id, connection_id, lower(title), id)
    WHERE deleted_at IS NULL;

CREATE TABLE product_variants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    external_id TEXT NOT NULL,
    sku TEXT,
    barcode TEXT,
    price NUMERIC(20,4) NOT NULL DEFAULT 0,
    compare_at_price NUMERIC(20,4),
    inventory_quantity BIGINT,
    raw_payload JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, product_id, external_id)
);

CREATE INDEX product_variants_sku_idx ON product_variants (tenant_id, lower(sku), id)
    WHERE sku IS NOT NULL;

CREATE TABLE orders (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    connection_id UUID NOT NULL REFERENCES commerce_connections(id) ON DELETE CASCADE,
    external_id TEXT NOT NULL,
    order_number TEXT NOT NULL,
    status TEXT NOT NULL,
    financial_status TEXT,
    fulfillment_status TEXT,
    currency CHAR(3) NOT NULL,
    subtotal NUMERIC(20,4) NOT NULL DEFAULT 0,
    discount_total NUMERIC(20,4) NOT NULL DEFAULT 0,
    tax_total NUMERIC(20,4) NOT NULL DEFAULT 0,
    shipping_total NUMERIC(20,4) NOT NULL DEFAULT 0,
    total NUMERIC(20,4) NOT NULL DEFAULT 0,
    ordered_at TIMESTAMPTZ NOT NULL,
    provider_updated_at TIMESTAMPTZ NOT NULL,
    synced_at TIMESTAMPTZ NOT NULL,
    deleted_at TIMESTAMPTZ,
    raw_payload JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, connection_id, external_id)
);

CREATE INDEX orders_list_idx ON orders (tenant_id, connection_id, ordered_at DESC, id DESC)
    WHERE deleted_at IS NULL;

CREATE TABLE order_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    order_id UUID NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    external_id TEXT NOT NULL,
    product_external_id TEXT,
    variant_external_id TEXT,
    sku TEXT,
    title TEXT NOT NULL,
    quantity BIGINT NOT NULL CHECK (quantity > 0),
    unit_price NUMERIC(20,4) NOT NULL,
    total_price NUMERIC(20,4) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, order_id, external_id)
);

CREATE TABLE webhook_inbox (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    connection_id UUID NOT NULL REFERENCES commerce_connections(id) ON DELETE CASCADE,
    provider TEXT NOT NULL,
    topic TEXT NOT NULL,
    deduplication_key TEXT NOT NULL,
    payload JSONB NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed_at TIMESTAMPTZ,
    processing_status TEXT NOT NULL DEFAULT 'pending' CHECK (processing_status IN ('pending', 'processing', 'processed', 'failed')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error TEXT,
    UNIQUE (tenant_id, connection_id, deduplication_key)
);

CREATE TABLE sync_jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    connection_id UUID NOT NULL REFERENCES commerce_connections(id) ON DELETE CASCADE,
    resource_type TEXT NOT NULL,
    resource_id TEXT,
    sync_type TEXT NOT NULL CHECK (sync_type IN ('initial', 'incremental', 'refresh', 'reconciliation')),
    cursor TEXT,
    watermark TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'succeeded', 'failed', 'cancelled')),
    priority INTEGER NOT NULL DEFAULT 100,
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    scheduled_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    lease_owner TEXT,
    lease_expires_at TIMESTAMPTZ,
    last_error TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX sync_jobs_active_resource_idx
    ON sync_jobs (tenant_id, connection_id, resource_type, resource_id, sync_type)
    WHERE status IN ('pending', 'running') AND sync_type = 'refresh';

CREATE UNIQUE INDEX sync_jobs_active_bulk_idx
    ON sync_jobs (tenant_id, connection_id, resource_type, sync_type)
    WHERE status IN ('pending', 'running') AND sync_type IN ('initial', 'reconciliation');

CREATE INDEX sync_jobs_claim_idx ON sync_jobs (priority, scheduled_at, created_at)
    WHERE status = 'pending';

CREATE TABLE audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    actor_id TEXT NOT NULL,
    action TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id TEXT,
    metadata JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS sync_jobs;
DROP TABLE IF EXISTS webhook_inbox;
DROP TABLE IF EXISTS order_items;
DROP TABLE IF EXISTS orders;
DROP TABLE IF EXISTS product_variants;
DROP TABLE IF EXISTS products;
DROP TABLE IF EXISTS provider_capabilities;
DROP TABLE IF EXISTS commerce_connections;
DROP TABLE IF EXISTS tenants;

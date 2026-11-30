-- +goose Up
CREATE UNIQUE INDEX shopify_shop_owner ON commerce_connections (shop_domain) WHERE provider = 'shopify';

-- +goose Down
DROP INDEX shopify_shop_owner;

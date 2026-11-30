-- +goose Up
CREATE ROLE ecommerce_webhook_lookup NOLOGIN NOSUPERUSER NOBYPASSRLS;
GRANT USAGE ON SCHEMA public TO ecommerce_webhook_lookup;
GRANT SELECT (tenant_id,id,provider,shop_domain,status) ON public.commerce_connections TO ecommerce_webhook_lookup;
ALTER POLICY tenant_isolation ON public.commerce_connections TO ecommerce_app;
CREATE POLICY shopify_webhook_lookup ON public.commerce_connections
    FOR SELECT TO ecommerce_webhook_lookup
    USING (provider = 'shopify' AND status IN ('pending','active','degraded'));

-- +goose StatementBegin
CREATE FUNCTION public.lookup_shopify_webhook_connection(domain text)
RETURNS TABLE (tenant_id uuid, connection_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog
AS $$
    SELECT c.tenant_id, c.id FROM public.commerce_connections AS c
    WHERE c.provider = 'shopify' AND c.shop_domain = domain
      AND c.status IN ('pending','active','degraded');
$$;
-- +goose StatementEnd
GRANT CREATE ON SCHEMA public TO ecommerce_webhook_lookup;
ALTER FUNCTION public.lookup_shopify_webhook_connection(text) OWNER TO ecommerce_webhook_lookup;
REVOKE CREATE ON SCHEMA public FROM ecommerce_webhook_lookup;
REVOKE ALL ON FUNCTION public.lookup_shopify_webhook_connection(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.lookup_shopify_webhook_connection(text) TO ecommerce_app;

-- +goose Down
DROP FUNCTION public.lookup_shopify_webhook_connection(text);
DROP POLICY shopify_webhook_lookup ON public.commerce_connections;
ALTER POLICY tenant_isolation ON public.commerce_connections TO PUBLIC;
REVOKE SELECT (tenant_id,id,provider,shop_domain,status) ON public.commerce_connections FROM ecommerce_webhook_lookup;
REVOKE USAGE ON SCHEMA public FROM ecommerce_webhook_lookup;
DROP ROLE ecommerce_webhook_lookup;

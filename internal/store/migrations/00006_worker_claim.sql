-- +goose Up
CREATE ROLE ecommerce_job_claim NOLOGIN NOSUPERUSER NOBYPASSRLS;
GRANT USAGE, CREATE ON SCHEMA public TO ecommerce_job_claim;
GRANT SELECT ON public.sync_jobs TO ecommerce_job_claim;
GRANT UPDATE (status, lease_owner, lease_expires_at, started_at, attempts, updated_at) ON public.sync_jobs TO ecommerce_job_claim;
ALTER POLICY tenant_isolation ON public.sync_jobs TO ecommerce_app;
CREATE POLICY worker_claim ON public.sync_jobs TO ecommerce_job_claim USING (true) WITH CHECK (true);

-- +goose StatementBegin
CREATE FUNCTION public.claim_sync_job(p_owner text)
RETURNS TABLE (tenant_id uuid, job_id uuid)
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog
AS $$
    WITH candidate AS (
        SELECT j.id FROM public.sync_jobs AS j
        WHERE (j.status = 'pending' AND j.scheduled_at <= now())
           OR (j.status = 'running' AND j.lease_expires_at <= now())
        ORDER BY j.priority,j.scheduled_at,j.id FOR UPDATE SKIP LOCKED LIMIT 1
    )
    UPDATE public.sync_jobs AS j
    SET status='running', lease_owner=p_owner, lease_expires_at=now()+interval '5 minutes',
        started_at=coalesce(j.started_at,now()), attempts=j.attempts+1, updated_at=now()
    FROM candidate WHERE j.id=candidate.id
    RETURNING j.tenant_id,j.id;
$$;
-- +goose StatementEnd
ALTER FUNCTION public.claim_sync_job(text) OWNER TO ecommerce_job_claim;
REVOKE CREATE ON SCHEMA public FROM ecommerce_job_claim;
REVOKE ALL ON FUNCTION public.claim_sync_job(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.claim_sync_job(text) TO ecommerce_app;

-- +goose Down
DROP FUNCTION public.claim_sync_job(text);
DROP POLICY worker_claim ON public.sync_jobs;
ALTER POLICY tenant_isolation ON public.sync_jobs TO PUBLIC;
REVOKE UPDATE (status, lease_owner, lease_expires_at, started_at, attempts, updated_at) ON public.sync_jobs FROM ecommerce_job_claim;
REVOKE SELECT ON public.sync_jobs FROM ecommerce_job_claim;
REVOKE USAGE ON SCHEMA public FROM ecommerce_job_claim;
DROP ROLE ecommerce_job_claim;

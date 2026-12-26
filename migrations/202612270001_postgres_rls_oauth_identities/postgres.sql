ALTER TABLE auth_oauth_identities ENABLE ROW LEVEL SECURITY;
ALTER TABLE auth_oauth_identities FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS auth_oauth_tenant_policy ON auth_oauth_identities;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON auth_oauth_identities;
CREATE POLICY hydrogo_tenant_isolation ON auth_oauth_identities
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));

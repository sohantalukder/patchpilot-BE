-- What a restore must keep: RLS per table, the service roles' attributes, the
-- number of policies and the migration version.
SELECT 'rls ' || n.nspname || '.' || c.relname || ' ' || c.relrowsecurity || ' ' || c.relforcerowsecurity
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND n.nspname IN ('public', 'auth', 'staff', 'ops') ORDER BY 1;
SELECT 'role ' || rolname || ' login=' || rolcanlogin || ' bypassrls=' || rolbypassrls || ' super=' || rolsuper
FROM pg_roles WHERE rolname LIKE 'pp\_%' ORDER BY 1;
SELECT 'policies ' || count(*) FROM pg_policies;
SELECT 'migration ' || max(version_id) FROM goose_db_version WHERE is_applied;

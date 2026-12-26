-- Row count of every application table, "schema.table rows", sorted. River's
-- job tables are left out: they churn and hold nothing a restore needs.
SELECT format('SELECT %L || '' '' || count(*) FROM %I.%I', n.nspname || '.' || c.relname, n.nspname, c.relname)
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND n.nspname IN ('public', 'auth', 'staff', 'ops') AND c.relname NOT LIKE 'river%'
ORDER BY 1 \gexec

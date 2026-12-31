-- Row count of every application table, "schema.table rows", sorted. River's
-- job tables are left out: they churn and hold nothing a restore needs. So are
-- the app monitoring tables whose rows dump-db.sh never backs up (ADR-0036 §20).
SELECT format('SELECT %L || '' '' || count(*) FROM %I.%I', n.nspname || '.' || c.relname, n.nspname, c.relname)
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND n.nspname IN ('public', 'auth', 'staff', 'ops') AND c.relname NOT LIKE 'river%'
  AND c.relname !~ '^(app_log_records|app_sessions|app_error_inbox|monitor_record_ids|app_error_events|app_issue|monitor_deletions|app_attachments)'
ORDER BY 1 \gexec

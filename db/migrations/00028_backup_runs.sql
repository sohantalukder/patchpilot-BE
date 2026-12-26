-- P12: each successful backup records when it finished (ADR-0032), so the
-- worker can report the newest as a metric and BackupMissing can alert. The
-- backup job writes as the postgres superuser; nobody else can write.

-- +goose Up
CREATE TABLE ops.backup_runs (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    finished_at timestamptz NOT NULL DEFAULT now(),
    backup      text NOT NULL CHECK (backup ~ '^[0-9]{8}T[0-9]{6}Z$')
);
GRANT SELECT (finished_at) ON ops.backup_runs TO pp_worker;

-- +goose Down
DROP TABLE ops.backup_runs;

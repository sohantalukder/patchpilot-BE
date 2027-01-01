-- Signed UI screens, P13 B2 (ADR-0035 amendment): the worker keeps the bytes of a verified JSON resource that looks
-- like a ui-v1 screen, so customer-api can check screens when a revision is drafted and preview them, without a
-- storage credential that reads verified objects.

-- +goose Up
CREATE TABLE data_screen_docs (
    org_id      uuid NOT NULL,
    artifact_id uuid NOT NULL,
    doc         bytea NOT NULL CHECK (octet_length(doc) BETWEEN 1 AND 262144),
    PRIMARY KEY (org_id, artifact_id),
    FOREIGN KEY (org_id, artifact_id) REFERENCES artifacts (org_id, id) ON DELETE CASCADE
);
ALTER TABLE data_screen_docs ENABLE ROW LEVEL SECURITY;
ALTER TABLE data_screen_docs FORCE ROW LEVEL SECURITY;
CREATE POLICY data_screen_docs_tenant ON data_screen_docs USING (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
CREATE POLICY data_screen_docs_purge ON data_screen_docs FOR ALL TO pp_owner USING (org_id = NULLIF(current_setting('app.purge_org_id', true), '')::uuid);
GRANT INSERT ON data_screen_docs TO pp_worker;
GRANT SELECT ON data_screen_docs TO pp_customer_api;

-- +goose Down
DROP TABLE data_screen_docs;

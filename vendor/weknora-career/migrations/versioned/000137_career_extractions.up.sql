-- Private parsing runs/outbox/output. No native knowledge/index/file handles.
CREATE TABLE career_extraction_runs (
 id UUID PRIMARY KEY,
 tenant_id BIGINT NOT NULL,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 document_id UUID NOT NULL, version_id UUID NOT NULL,
 source_sha256 CHAR(64) NOT NULL CHECK(source_sha256 ~ '^[0-9a-f]{64}$'),
 parser_version VARCHAR(160) NOT NULL CHECK(length(parser_version)>0),
 status VARCHAR(16) NOT NULL CHECK(status IN ('queued','running','succeeded','failed','cancelled','timed_out')),
 attempt INTEGER NOT NULL CHECK(attempt BETWEEN 1 AND 5),
 parent_run_id UUID,
 created_at TIMESTAMPTZ NOT NULL, started_at TIMESTAMPTZ, finished_at TIMESTAMPTZ,
 deadline_at TIMESTAMPTZ NOT NULL, timeout_seconds INTEGER NOT NULL CHECK(timeout_seconds=30),
 error_code VARCHAR(80) NOT NULL DEFAULT '', has_output BOOLEAN NOT NULL DEFAULT false,
 events JSONB NOT NULL CHECK(jsonb_typeof(events)='array' AND jsonb_array_length(events) BETWEEN 1 AND 4),
 membership_id BIGINT NOT NULL CHECK(membership_id>0), membership_updated_at TIMESTAMPTZ NOT NULL,
 user_updated_at TIMESTAMPTZ NOT NULL,
 lease_token VARCHAR(36) NOT NULL DEFAULT '', next_dispatch_at TIMESTAMPTZ NOT NULL,
 enqueue_attempts INTEGER NOT NULL DEFAULT 0 CHECK(enqueue_attempts>=0),
 UNIQUE(id,tenant_id,subject_id),
 UNIQUE(id,document_id,version_id,tenant_id,subject_id,parser_version),
 FOREIGN KEY(version_id,document_id,tenant_id,subject_id)
   REFERENCES career_document_versions(id,document_id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(parent_run_id,document_id,version_id,tenant_id,subject_id,parser_version)
   REFERENCES career_extraction_runs(id,document_id,version_id,tenant_id,subject_id,parser_version) ON DELETE CASCADE,
 CHECK((parent_run_id IS NULL AND attempt=1) OR (parent_run_id IS NOT NULL AND attempt>1)),
 CHECK((status IN ('queued','running') AND finished_at IS NULL AND has_output=false) OR
       (status IN ('succeeded','failed','cancelled','timed_out') AND finished_at IS NOT NULL)),
 CHECK((status='succeeded' AND has_output=true) OR (status<>'succeeded' AND has_output=false))
);
CREATE UNIQUE INDEX career_extraction_one_initial ON career_extraction_runs(version_id,parser_version) WHERE parent_run_id IS NULL;
CREATE UNIQUE INDEX career_extraction_one_child ON career_extraction_runs(parent_run_id) WHERE parent_run_id IS NOT NULL;
CREATE INDEX career_extraction_owner ON career_extraction_runs(tenant_id,subject_id,created_at DESC,id DESC);
CREATE INDEX career_extraction_dispatch ON career_extraction_runs(status,next_dispatch_at,deadline_at);
CREATE TABLE career_extraction_outputs (
 run_id UUID PRIMARY KEY, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 markdown TEXT NOT NULL CHECK(octet_length(markdown) BETWEEN 1 AND 1048576),
 source_blocks JSONB NOT NULL CHECK(jsonb_typeof(source_blocks)='array' AND jsonb_array_length(source_blocks)<=10000),
 metadata JSONB NOT NULL CHECK(jsonb_typeof(metadata)='object'),
 byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 4194304),
 FOREIGN KEY(run_id,tenant_id,subject_id) REFERENCES career_extraction_runs(id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE TABLE career_extraction_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),
 fingerprint VARCHAR(64) NOT NULL,
 run_id UUID REFERENCES career_extraction_runs(id) ON DELETE SET NULL,
 PRIMARY KEY(tenant_id,subject_id,request_key),
 FOREIGN KEY(run_id,tenant_id,subject_id) REFERENCES career_extraction_runs(id,tenant_id,subject_id)
);
CREATE INDEX career_extraction_receipt_run ON career_extraction_receipts(run_id);
-- ON DELETE CASCADE alone removes output, but a minimal replay tombstone must
-- not retain the deleted run/source binding or request fingerprint.
CREATE FUNCTION career_extraction_receipt_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 UPDATE career_extraction_receipts SET run_id=NULL,fingerprint=''
 WHERE run_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;
 RETURN OLD;
END;
$$;
CREATE TRIGGER career_extraction_receipt_tombstone_before_delete
 BEFORE DELETE ON career_extraction_runs FOR EACH ROW EXECUTE FUNCTION career_extraction_receipt_tombstone();

-- Evidence-bound Career review snapshots remain private staging, never native RAG.
CREATE TABLE career_structure_sets (
 id UUID PRIMARY KEY, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 document_id UUID NOT NULL, version_id UUID NOT NULL,
 document_kind VARCHAR(10) NOT NULL CHECK(document_kind IN ('resume','job')),
 source_sha256 CHAR(64) NOT NULL CHECK(source_sha256 ~ '^[0-9a-f]{64}$'),
 text_sha256 CHAR(64) NOT NULL CHECK(text_sha256 ~ '^[0-9a-f]{64}$'),
 source_provenance VARCHAR(30) NOT NULL,
 extraction_run_id UUID, parser_version VARCHAR(160),
 schema_version VARCHAR(80) NOT NULL, ruleset_version VARCHAR(80) NOT NULL,
 current_revision INTEGER NOT NULL CHECK(current_revision BETWEEN 1 AND 50),
 created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL,
 UNIQUE(id,tenant_id,subject_id),
 FOREIGN KEY(version_id,document_id,tenant_id,subject_id)
 REFERENCES career_document_versions(id,document_id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(extraction_run_id,document_id,version_id,tenant_id,subject_id,parser_version)
 REFERENCES career_extraction_runs(id,document_id,version_id,tenant_id,subject_id,parser_version) ON DELETE CASCADE,
 FOREIGN KEY(extraction_run_id) REFERENCES career_extraction_outputs(run_id) ON DELETE CASCADE,
 CHECK((document_kind='resume' AND source_provenance='extracted_resume' AND extraction_run_id IS NOT NULL AND parser_version IS NOT NULL) OR
       (document_kind='job' AND source_provenance='provided_job_text' AND extraction_run_id IS NULL AND parser_version IS NULL))
);
CREATE INDEX career_structure_source ON career_structure_sets(tenant_id,subject_id,document_id,version_id,created_at DESC,id DESC);
CREATE TABLE career_structure_snapshots (
 set_id UUID NOT NULL, revision INTEGER NOT NULL CHECK(revision BETWEEN 1 AND 50),
 tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 claims JSONB NOT NULL CHECK(jsonb_typeof(claims)='array' AND jsonb_array_length(claims)<=200),
 diagnostics JSONB NOT NULL CHECK(jsonb_typeof(diagnostics)='array'),
 claim_count INTEGER NOT NULL CHECK(claim_count BETWEEN 0 AND 200),
 confirmed_count INTEGER NOT NULL CHECK(confirmed_count BETWEEN 0 AND claim_count),
 byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 1048576),
 created_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(set_id,revision),
 FOREIGN KEY(set_id,tenant_id,subject_id) REFERENCES career_structure_sets(id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE INDEX career_structure_snapshot_owner ON career_structure_snapshots(tenant_id,subject_id);
CREATE TABLE career_structure_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),
 fingerprint VARCHAR(64) NOT NULL, set_id UUID REFERENCES career_structure_sets(id) ON DELETE SET NULL,
 PRIMARY KEY(tenant_id,subject_id,request_key),
 FOREIGN KEY(set_id,tenant_id,subject_id) REFERENCES career_structure_sets(id,tenant_id,subject_id)
);
CREATE INDEX career_structure_receipt_set ON career_structure_receipts(set_id);
CREATE FUNCTION career_structure_receipt_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 UPDATE career_structure_receipts SET set_id=NULL,fingerprint=''
 WHERE set_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;
 RETURN OLD;
END;
$$;
CREATE TRIGGER career_structure_receipt_tombstone_before_delete BEFORE DELETE ON career_structure_sets
 FOR EACH ROW EXECUTE FUNCTION career_structure_receipt_tombstone();
-- Review never edits a historical snapshot; only appends a new revision.
CREATE FUNCTION career_structure_snapshot_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'private structured snapshots are immutable'; END;
$$;
CREATE TRIGGER career_structure_snapshot_no_update BEFORE UPDATE ON career_structure_snapshots
 FOR EACH ROW EXECUTE FUNCTION career_structure_snapshot_immutable();

CREATE FUNCTION career_structure_basis_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (to_jsonb(NEW)-'current_revision'-'updated_at') IS DISTINCT FROM (to_jsonb(OLD)-'current_revision'-'updated_at') THEN
  RAISE EXCEPTION 'private structured basis is immutable';
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER career_structure_basis_no_update BEFORE UPDATE ON career_structure_sets
 FOR EACH ROW EXECUTE FUNCTION career_structure_basis_immutable();

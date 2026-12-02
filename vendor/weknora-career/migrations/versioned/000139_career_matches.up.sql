-- Match reports remain private user-reviewed evidence coverage, never a hiring
-- prediction or a native KB/index resource. Pin both exact revision and owner.
ALTER TABLE career_structure_snapshots ADD CONSTRAINT career_structure_snapshot_exact_owner
 UNIQUE(set_id,revision,tenant_id,subject_id);
CREATE TABLE career_match_reports (
 id UUID PRIMARY KEY, tenant_id BIGINT NOT NULL,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 resume_structure_id UUID NOT NULL, resume_revision INTEGER NOT NULL CHECK(resume_revision BETWEEN 1 AND 50),
 job_structure_id UUID NOT NULL, job_revision INTEGER NOT NULL CHECK(job_revision BETWEEN 1 AND 50),
 basis JSONB NOT NULL CHECK(jsonb_typeof(basis)='object'),
 current_revision INTEGER NOT NULL CHECK(current_revision BETWEEN 1 AND 50),
 created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL,
 UNIQUE(id,tenant_id,subject_id),
 FOREIGN KEY(resume_structure_id,tenant_id,subject_id) REFERENCES career_structure_sets(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(job_structure_id,tenant_id,subject_id) REFERENCES career_structure_sets(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(resume_structure_id,resume_revision,tenant_id,subject_id)
 REFERENCES career_structure_snapshots(set_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(job_structure_id,job_revision,tenant_id,subject_id)
 REFERENCES career_structure_snapshots(set_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK(resume_structure_id<>job_structure_id),
 CHECK((basis#>>'{resume,structure_id}'=resume_structure_id::text AND
       basis#>>'{job,structure_id}'=job_structure_id::text AND
       (basis#>>'{resume,revision}')::integer=resume_revision AND
       (basis#>>'{job,revision}')::integer=job_revision AND
       basis#>>'{resume,source,document_kind}'='resume' AND basis#>>'{job,source,document_kind}'='job') IS TRUE)
);
CREATE INDEX career_match_owner ON career_match_reports(tenant_id,subject_id,created_at DESC,id DESC);
CREATE INDEX career_match_resume ON career_match_reports(resume_structure_id,resume_revision);
CREATE INDEX career_match_job ON career_match_reports(job_structure_id,job_revision);
CREATE TABLE career_match_snapshots (
 report_id UUID NOT NULL, revision INTEGER NOT NULL CHECK(revision BETWEEN 1 AND 50),
 tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 content JSONB NOT NULL CHECK((jsonb_typeof(content)='object' AND jsonb_typeof(content->'assessments')='array' AND jsonb_array_length(content->'assessments') BETWEEN 1 AND 200) IS TRUE),
 byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 1048576),
 created_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(report_id,revision),
 FOREIGN KEY(report_id,tenant_id,subject_id) REFERENCES career_match_reports(id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE INDEX career_match_snapshot_owner ON career_match_snapshots(tenant_id,subject_id);
CREATE TABLE career_match_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'), fingerprint VARCHAR(64) NOT NULL,
 report_id UUID REFERENCES career_match_reports(id) ON DELETE SET NULL,
 PRIMARY KEY(tenant_id,subject_id,request_key),
 FOREIGN KEY(report_id,tenant_id,subject_id) REFERENCES career_match_reports(id,tenant_id,subject_id)
);
CREATE INDEX career_match_receipt_report ON career_match_receipts(report_id);
CREATE FUNCTION career_match_receipt_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 UPDATE career_match_receipts SET report_id=NULL,fingerprint=''
 WHERE report_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;
 RETURN OLD;
END;
$$;
CREATE TRIGGER career_match_receipt_tombstone_before_delete BEFORE DELETE ON career_match_reports
 FOR EACH ROW EXECUTE FUNCTION career_match_receipt_tombstone();
CREATE FUNCTION career_match_snapshot_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'private match snapshots are immutable'; END;
$$;
CREATE TRIGGER career_match_snapshot_no_update BEFORE UPDATE ON career_match_snapshots
 FOR EACH ROW EXECUTE FUNCTION career_match_snapshot_immutable();
CREATE FUNCTION career_match_basis_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (to_jsonb(NEW)-'current_revision'-'updated_at') IS DISTINCT FROM (to_jsonb(OLD)-'current_revision'-'updated_at') THEN
  RAISE EXCEPTION 'private match basis is immutable';
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER career_match_basis_no_update BEFORE UPDATE ON career_match_reports
 FOR EACH ROW EXECUTE FUNCTION career_match_basis_immutable();

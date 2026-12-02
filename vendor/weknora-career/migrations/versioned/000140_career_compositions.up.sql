-- Baseline only. No generation/proposal writes exist until fenced attempts are implemented.
CREATE TABLE career_compositions (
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
CREATE INDEX career_composition_owner ON career_compositions(tenant_id,subject_id,created_at DESC,id DESC);
CREATE INDEX career_composition_resume ON career_compositions(resume_structure_id,resume_revision);
CREATE INDEX career_composition_job ON career_compositions(job_structure_id,job_revision);
CREATE TABLE career_composition_snapshots (
 composition_id UUID NOT NULL, revision INTEGER NOT NULL CHECK(revision BETWEEN 1 AND 50),
 tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 stage TEXT NOT NULL CHECK(stage='baseline'),
 group_order JSONB NOT NULL CHECK((jsonb_typeof(group_order)='array' AND jsonb_array_length(group_order) BETWEEN 1 AND 200) IS TRUE),
 byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 1048576),
 created_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(composition_id,revision),
 FOREIGN KEY(composition_id,tenant_id,subject_id) REFERENCES career_compositions(id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE INDEX career_composition_snapshot_owner ON career_composition_snapshots(tenant_id,subject_id);
CREATE TABLE career_composition_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'), fingerprint VARCHAR(64) NOT NULL,
 composition_id UUID REFERENCES career_compositions(id) ON DELETE SET NULL,
 PRIMARY KEY(tenant_id,subject_id,request_key),
 FOREIGN KEY(composition_id,tenant_id,subject_id) REFERENCES career_compositions(id,tenant_id,subject_id)
);
CREATE INDEX career_composition_receipt_report ON career_composition_receipts(composition_id);
CREATE FUNCTION career_composition_receipt_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 UPDATE career_composition_receipts SET composition_id=NULL,fingerprint=''
 WHERE composition_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;
 RETURN OLD;
END;
$$;
CREATE TRIGGER career_composition_receipt_tombstone_before_delete BEFORE DELETE ON career_compositions
 FOR EACH ROW EXECUTE FUNCTION career_composition_receipt_tombstone();
CREATE FUNCTION career_composition_snapshot_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'private match snapshots are immutable'; END;
$$;
CREATE TRIGGER career_composition_snapshot_no_update BEFORE UPDATE ON career_composition_snapshots
 FOR EACH ROW EXECUTE FUNCTION career_composition_snapshot_immutable();
CREATE FUNCTION career_composition_basis_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (to_jsonb(NEW)-'current_revision'-'updated_at') IS DISTINCT FROM (to_jsonb(OLD)-'current_revision'-'updated_at') THEN
  RAISE EXCEPTION 'private match basis is immutable';
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER career_composition_basis_no_update BEFORE UPDATE ON career_compositions
 FOR EACH ROW EXECUTE FUNCTION career_composition_basis_immutable();

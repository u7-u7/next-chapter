ALTER TABLE career_match_snapshots ADD CONSTRAINT career_roadmap_match_exact_owner UNIQUE(report_id,revision,tenant_id,subject_id);
ALTER TABLE career_interview_generation_outputs ADD CONSTRAINT career_roadmap_review_exact_owner UNIQUE(run_id,session_id,tenant_id,subject_id);
CREATE TABLE career_roadmaps (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),current_revision BIGINT NOT NULL CHECK(current_revision BETWEEN 1 AND 1000),basis JSONB,
 resume_structure_id UUID,resume_revision INTEGER,job_structure_id UUID,job_revision INTEGER,created_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL,
 UNIQUE(id,tenant_id,subject_id),
 FOREIGN KEY(resume_structure_id,resume_revision,tenant_id,subject_id) REFERENCES career_structure_snapshots(set_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(job_structure_id,job_revision,tenant_id,subject_id) REFERENCES career_structure_snapshots(set_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK((basis IS NULL AND resume_structure_id IS NULL AND resume_revision IS NULL AND job_structure_id IS NULL AND job_revision IS NULL) OR
 (basis IS NOT NULL AND resume_structure_id IS NOT NULL AND resume_revision IS NOT NULL AND job_structure_id IS NOT NULL AND job_revision IS NOT NULL AND
 ((basis#>>'{resume,structure_id}')=resume_structure_id::text AND (basis#>>'{job,structure_id}')=job_structure_id::text AND (basis#>>'{resume,revision}')::integer=resume_revision AND (basis#>>'{job,revision}')::integer=job_revision) IS TRUE))
);
CREATE INDEX career_roadmap_owner ON career_roadmaps(tenant_id,subject_id,updated_at DESC,id DESC);
CREATE TABLE career_roadmap_snapshots (
 roadmap_id UUID NOT NULL,revision BIGINT NOT NULL CHECK(revision BETWEEN 1 AND 1000),tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,operation TEXT NOT NULL CHECK(operation IN('create','edit','reschedule','checkin','revoke')),
 content JSONB NOT NULL CHECK(jsonb_typeof(content)='object'),byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 1048576),created_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(roadmap_id,revision),UNIQUE(roadmap_id,revision,tenant_id,subject_id),
 FOREIGN KEY(roadmap_id,tenant_id,subject_id) REFERENCES career_roadmaps(id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE TABLE career_roadmap_events (
 id UUID PRIMARY KEY,roadmap_id UUID NOT NULL,revision BIGINT NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,kind TEXT NOT NULL CHECK(kind IN('checkin','revoke')),body JSONB NOT NULL CHECK(jsonb_typeof(body)='object'),byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 1048576),created_at TIMESTAMPTZ NOT NULL,
 FOREIGN KEY(roadmap_id,revision,tenant_id,subject_id) REFERENCES career_roadmap_snapshots(roadmap_id,revision,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE TABLE career_roadmap_source_links (
 roadmap_id UUID NOT NULL,ref_hash CHAR(64) NOT NULL CHECK(ref_hash ~ '^[0-9a-f]{64}$'),tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,ref JSONB NOT NULL CHECK(jsonb_typeof(ref)='object'),report_id UUID,report_revision INTEGER,run_id UUID,session_id UUID,
 PRIMARY KEY(roadmap_id,ref_hash),
 FOREIGN KEY(roadmap_id,tenant_id,subject_id) REFERENCES career_roadmaps(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(report_id,report_revision,tenant_id,subject_id) REFERENCES career_match_snapshots(report_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(run_id,session_id,tenant_id,subject_id) REFERENCES career_interview_generation_outputs(run_id,session_id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK((report_id IS NOT NULL AND report_revision IS NOT NULL AND run_id IS NULL AND session_id IS NULL) OR (report_id IS NULL AND report_revision IS NULL AND run_id IS NOT NULL AND session_id IS NOT NULL))
);
CREATE TABLE career_roadmap_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL,request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),operation TEXT NOT NULL CHECK(operation IN('create','edit','reschedule','checkin','revoke','delete')),fingerprint VARCHAR(64) NOT NULL,roadmap_id UUID,revision BIGINT,deleted BOOLEAN NOT NULL DEFAULT false,
 PRIMARY KEY(tenant_id,subject_id,request_key),
 FOREIGN KEY(roadmap_id,revision,tenant_id,subject_id) REFERENCES career_roadmap_snapshots(roadmap_id,revision,tenant_id,subject_id),
 CHECK((roadmap_id IS NOT NULL AND revision IS NOT NULL AND fingerprint ~ '^[0-9a-f]{64}$' AND deleted=false) OR
 (roadmap_id IS NULL AND revision IS NULL AND ((fingerprint='' AND deleted=false) OR (operation='delete' AND deleted=true AND fingerprint ~ '^[0-9a-f]{64}$'))))
);
CREATE INDEX career_roadmap_receipts_plan ON career_roadmap_receipts(roadmap_id);
CREATE FUNCTION career_roadmap_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 UPDATE career_roadmap_receipts SET roadmap_id=NULL,revision=NULL,fingerprint='',deleted=false WHERE roadmap_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;RETURN OLD;
END $$;
CREATE TRIGGER career_roadmap_tombstone BEFORE DELETE ON career_roadmaps FOR EACH ROW EXECUTE FUNCTION career_roadmap_tombstone();
CREATE FUNCTION career_roadmap_dependency_delete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 DELETE FROM career_roadmaps WHERE id=OLD.roadmap_id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;RETURN OLD;
END $$;
CREATE TRIGGER career_roadmap_dependency_delete AFTER DELETE ON career_roadmap_source_links FOR EACH ROW EXECUTE FUNCTION career_roadmap_dependency_delete();
CREATE FUNCTION career_roadmap_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'learning history and source links immutable'; END $$;
CREATE TRIGGER career_roadmap_snapshot_immutable BEFORE UPDATE ON career_roadmap_snapshots FOR EACH ROW EXECUTE FUNCTION career_roadmap_immutable();
CREATE TRIGGER career_roadmap_event_immutable BEFORE UPDATE ON career_roadmap_events FOR EACH ROW EXECUTE FUNCTION career_roadmap_immutable();
CREATE TRIGGER career_roadmap_link_immutable BEFORE UPDATE ON career_roadmap_source_links FOR EACH ROW EXECUTE FUNCTION career_roadmap_immutable();
CREATE FUNCTION career_roadmap_basis_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (to_jsonb(NEW)-ARRAY['current_revision','updated_at']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['current_revision','updated_at']) OR NEW.current_revision<>OLD.current_revision+1 THEN RAISE EXCEPTION 'learning plan basis/revision protected'; END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_roadmap_basis_guard BEFORE UPDATE ON career_roadmaps FOR EACH ROW EXECUTE FUNCTION career_roadmap_basis_guard();

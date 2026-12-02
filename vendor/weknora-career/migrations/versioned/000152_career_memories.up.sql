CREATE TABLE career_memories (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),current_revision BIGINT NOT NULL CHECK(current_revision BETWEEN 1 AND 100),created_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL,UNIQUE(id,tenant_id,subject_id)
);
CREATE INDEX career_memory_owner ON career_memories(tenant_id,subject_id,updated_at DESC,id DESC);
CREATE TABLE career_memory_snapshots (
 memory_id UUID NOT NULL,revision BIGINT NOT NULL CHECK(revision BETWEEN 1 AND 100),tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,operation TEXT NOT NULL CHECK(operation IN('create','edit','confirm')),content JSONB NOT NULL CHECK(jsonb_typeof(content)='object'),byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 65536),created_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(memory_id,revision),UNIQUE(memory_id,revision,tenant_id,subject_id),FOREIGN KEY(memory_id,tenant_id,subject_id) REFERENCES career_memories(id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE TABLE career_memory_source_links (
 memory_id UUID NOT NULL,ref_hash CHAR(64) NOT NULL CHECK(ref_hash ~ '^[0-9a-f]{64}$'),tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,ref JSONB NOT NULL CHECK(jsonb_typeof(ref)='object'),report_id UUID,report_revision INTEGER,run_id UUID,session_id UUID,roadmap_id UUID,roadmap_revision BIGINT,
 PRIMARY KEY(memory_id,ref_hash),FOREIGN KEY(memory_id,tenant_id,subject_id) REFERENCES career_memories(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(report_id,report_revision,tenant_id,subject_id) REFERENCES career_match_snapshots(report_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(run_id,session_id,tenant_id,subject_id) REFERENCES career_interview_generation_outputs(run_id,session_id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(roadmap_id,roadmap_revision,tenant_id,subject_id) REFERENCES career_roadmap_snapshots(roadmap_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK((report_id IS NOT NULL AND report_revision IS NOT NULL AND run_id IS NULL AND session_id IS NULL AND roadmap_id IS NULL AND roadmap_revision IS NULL) OR
 (report_id IS NULL AND report_revision IS NULL AND run_id IS NOT NULL AND session_id IS NOT NULL AND roadmap_id IS NULL AND roadmap_revision IS NULL) OR
 (report_id IS NULL AND report_revision IS NULL AND run_id IS NULL AND session_id IS NULL AND roadmap_id IS NOT NULL AND roadmap_revision IS NOT NULL))
);
CREATE TABLE career_memory_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL,request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),operation TEXT NOT NULL CHECK(operation IN('create','edit','confirm','reject','delete')),fingerprint VARCHAR(64) NOT NULL,memory_id UUID,revision BIGINT,deleted BOOLEAN NOT NULL DEFAULT false,
 PRIMARY KEY(tenant_id,subject_id,request_key),FOREIGN KEY(memory_id,revision,tenant_id,subject_id) REFERENCES career_memory_snapshots(memory_id,revision,tenant_id,subject_id),
 CHECK((memory_id IS NOT NULL AND revision IS NOT NULL AND fingerprint ~ '^[0-9a-f]{64}$' AND deleted=false) OR
 (memory_id IS NULL AND revision IS NULL AND ((fingerprint='' AND deleted=false) OR (operation IN('delete','reject') AND deleted=true AND fingerprint ~ '^[0-9a-f]{64}$'))))
);
CREATE INDEX career_memory_receipt_target ON career_memory_receipts(memory_id);
CREATE FUNCTION career_memory_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 UPDATE career_memory_receipts SET memory_id=NULL,revision=NULL,fingerprint='',deleted=false WHERE memory_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;RETURN OLD;
END $$;
CREATE TRIGGER career_memory_tombstone BEFORE DELETE ON career_memories FOR EACH ROW EXECUTE FUNCTION career_memory_tombstone();
CREATE FUNCTION career_memory_dependency_delete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 DELETE FROM career_memories WHERE id=OLD.memory_id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;RETURN OLD;
END $$;
CREATE TRIGGER career_memory_dependency_delete AFTER DELETE ON career_memory_source_links FOR EACH ROW EXECUTE FUNCTION career_memory_dependency_delete();
CREATE FUNCTION career_memory_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'private memory history and source links immutable';END $$;
CREATE TRIGGER career_memory_snapshot_immutable BEFORE UPDATE ON career_memory_snapshots FOR EACH ROW EXECUTE FUNCTION career_memory_immutable();
CREATE TRIGGER career_memory_link_immutable BEFORE UPDATE ON career_memory_source_links FOR EACH ROW EXECUTE FUNCTION career_memory_immutable();
CREATE FUNCTION career_memory_revision_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (to_jsonb(NEW)-ARRAY['current_revision','updated_at']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['current_revision','updated_at']) OR NEW.current_revision<>OLD.current_revision+1 THEN RAISE EXCEPTION 'private memory revision protected';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_memory_revision_guard BEFORE UPDATE ON career_memories FOR EACH ROW EXECUTE FUNCTION career_memory_revision_guard();

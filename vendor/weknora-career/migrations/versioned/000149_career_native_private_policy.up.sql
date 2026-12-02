-- PostgreSQL metadata only. No pg_search/vector dependency or ordinary native rows.
CREATE TABLE career_native_source_policies (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),scope TEXT NOT NULL CHECK(scope='career_private'),
 generation BIGINT NOT NULL,status TEXT NOT NULL,
 membership_id BIGINT NOT NULL,membership_updated_at TIMESTAMPTZ NOT NULL,user_updated_at TIMESTAMPTZ NOT NULL,
 created_at TIMESTAMPTZ NOT NULL,tombstoned_at TIMESTAMPTZ,
 UNIQUE(id,tenant_id,subject_id),UNIQUE(id,generation,tenant_id,subject_id),
 CHECK((generation=1 AND status='active' AND tombstoned_at IS NULL) OR (generation=2 AND status='tombstoned' AND tombstoned_at IS NOT NULL))
);
CREATE INDEX career_native_policies_owner ON career_native_source_policies(tenant_id,subject_id,created_at DESC,id DESC);
CREATE TABLE career_native_source_bindings (
 policy_id UUID PRIMARY KEY,generation BIGINT NOT NULL CHECK(generation=1),tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 document_kind TEXT NOT NULL CHECK(document_kind IN('resume','job')),document_id UUID NOT NULL,version_id UUID NOT NULL,extraction_run_id UUID,parser_version VARCHAR(160),
 source_sha256 CHAR(64) NOT NULL CHECK(source_sha256 ~ '^[0-9a-f]{64}$'),text_sha256 CHAR(64) NOT NULL CHECK(text_sha256 ~ '^[0-9a-f]{64}$'),source_provenance TEXT NOT NULL,
 UNIQUE(policy_id,generation,tenant_id,subject_id),
 UNIQUE NULLS NOT DISTINCT(tenant_id,subject_id,document_id,version_id,extraction_run_id),
 FOREIGN KEY(policy_id,generation,tenant_id,subject_id) REFERENCES career_native_source_policies(id,generation,tenant_id,subject_id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY(version_id,document_id,tenant_id,subject_id) REFERENCES career_document_versions(id,document_id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(extraction_run_id,document_id,version_id,tenant_id,subject_id,parser_version) REFERENCES career_extraction_runs(id,document_id,version_id,tenant_id,subject_id,parser_version) ON DELETE CASCADE,
 FOREIGN KEY(extraction_run_id) REFERENCES career_extraction_outputs(run_id) ON DELETE CASCADE,
 CHECK((document_kind='resume' AND source_provenance='extracted_resume' AND extraction_run_id IS NOT NULL AND parser_version IS NOT NULL) OR
 (document_kind='job' AND source_provenance='provided_job_text' AND extraction_run_id IS NULL AND parser_version IS NULL))
);
CREATE TABLE career_native_policy_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL,request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),fingerprint VARCHAR(64) NOT NULL,policy_id UUID,
 PRIMARY KEY(tenant_id,subject_id,request_key),
 FOREIGN KEY(policy_id,tenant_id,subject_id) REFERENCES career_native_source_policies(id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK((fingerprint='' AND policy_id IS NULL) OR (fingerprint ~ '^[0-9a-f]{64}$' AND policy_id IS NOT NULL))
);
CREATE INDEX career_native_receipts_policy ON career_native_policy_receipts(policy_id);
CREATE TABLE career_native_purge_intents (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,policy_id UUID NOT NULL,
 target_generation BIGINT NOT NULL CHECK(target_generation=1),tombstone_generation BIGINT NOT NULL CHECK(tombstone_generation=2),state TEXT NOT NULL CHECK(state='pending'),created_at TIMESTAMPTZ NOT NULL,
 UNIQUE(policy_id,target_generation),
 FOREIGN KEY(policy_id,tenant_id,subject_id) REFERENCES career_native_source_policies(id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE INDEX career_native_purge_owner ON career_native_purge_intents(tenant_id,subject_id,created_at,id);
CREATE FUNCTION career_native_policy_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (to_jsonb(NEW)-ARRAY['generation','status','tombstoned_at']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['generation','status','tombstoned_at']) OR
 NOT(OLD.status='active' AND OLD.generation=1 AND NEW.status='tombstoned' AND NEW.generation=2 AND NEW.tombstoned_at IS NOT NULL) THEN RAISE EXCEPTION 'private native policy immutable except one-way tombstone'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_native_policy_guard BEFORE UPDATE ON career_native_source_policies FOR EACH ROW EXECUTE FUNCTION career_native_policy_guard();
CREATE FUNCTION career_native_binding_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'private native source binding immutable'; END $$;
CREATE TRIGGER career_native_binding_guard BEFORE UPDATE ON career_native_source_bindings FOR EACH ROW EXECUTE FUNCTION career_native_binding_guard();
CREATE FUNCTION career_native_binding_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE changed INTEGER;
BEGIN
 UPDATE career_native_source_policies SET generation=2,status='tombstoned',tombstoned_at=CURRENT_TIMESTAMP
 WHERE id=OLD.policy_id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id AND generation=OLD.generation AND status='active';
 GET DIAGNOSTICS changed=ROW_COUNT;
 IF changed=1 THEN
  UPDATE career_native_policy_receipts SET policy_id=NULL,fingerprint='' WHERE policy_id=OLD.policy_id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;
  INSERT INTO career_native_purge_intents(id,tenant_id,subject_id,policy_id,target_generation,tombstone_generation,state,created_at)
   VALUES(gen_random_uuid(),OLD.tenant_id,OLD.subject_id,OLD.policy_id,OLD.generation,2,'pending',CURRENT_TIMESTAMP) ON CONFLICT(policy_id,target_generation) DO NOTHING;
 END IF;
 RETURN OLD;
END $$;
CREATE TRIGGER career_native_binding_tombstone BEFORE DELETE ON career_native_source_bindings FOR EACH ROW EXECUTE FUNCTION career_native_binding_tombstone();

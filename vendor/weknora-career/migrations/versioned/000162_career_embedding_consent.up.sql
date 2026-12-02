-- Independent one-request consent and budget facts. No extension installation,
-- source transmission, model discovery or deployment opt-in occurs here.
ALTER TABLE career_model_request_reservations DROP CONSTRAINT career_model_request_reservations_operation_check;
ALTER TABLE career_model_request_reservations ADD CONSTRAINT career_model_request_reservations_operation_check
 CHECK(operation IN('composition','interview','roadmap','embedding'));

CREATE TABLE career_embedding_intents (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 policy_id UUID NOT NULL,generation BIGINT NOT NULL CHECK(generation=1),
 model_id VARCHAR(256) NOT NULL,model_digest CHAR(64) NOT NULL CHECK(model_digest ~ '^[0-9a-f]{64}$'),
 credential_revision BIGINT NOT NULL CHECK(credential_revision>=0),credential_binding VARCHAR(64) NOT NULL,
 CHECK((credential_revision=0 AND credential_binding='') OR (credential_revision>0 AND credential_binding ~ '^[0-9a-f]{64}$')),
 payload_digest CHAR(64) NOT NULL CHECK(payload_digest ~ '^[0-9a-f]{64}$'),
 provider VARCHAR(256) NOT NULL,model_name VARCHAR(256) NOT NULL,destination TEXT NOT NULL,
 dimensions INTEGER NOT NULL CHECK(dimensions BETWEEN 1 AND 4096),batch_size INTEGER NOT NULL CHECK(batch_size BETWEEN 1 AND 20),
 batch_offset INTEGER NOT NULL CHECK(batch_offset>=0 AND batch_offset%batch_size=0),
 chunk_count INTEGER NOT NULL CHECK(chunk_count BETWEEN 1 AND 50000),text_runes INTEGER NOT NULL CHECK(text_runes>0),
 span_starts JSONB NOT NULL CHECK(jsonb_typeof(span_starts)='array' AND jsonb_array_length(span_starts) BETWEEN 1 AND 20),
 created_at TIMESTAMPTZ NOT NULL,expires_at TIMESTAMPTZ NOT NULL CHECK(expires_at=created_at+interval '5 minutes'),
 consumed_at TIMESTAMPTZ,run_id UUID,
 CHECK((consumed_at IS NULL AND run_id IS NULL) OR (consumed_at IS NOT NULL AND run_id IS NOT NULL)),
 UNIQUE(id,tenant_id,subject_id,policy_id,generation,model_digest,dimensions),
 UNIQUE(id,tenant_id,subject_id),
 FOREIGN KEY(policy_id,generation,tenant_id,subject_id) REFERENCES career_native_source_bindings(policy_id,generation,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE INDEX career_embedding_intents_owner ON career_embedding_intents(tenant_id,subject_id,created_at);

CREATE TABLE career_embedding_runs (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 intent_id UUID NOT NULL UNIQUE,model_id VARCHAR(256) NOT NULL,model_digest CHAR(64) NOT NULL,
 request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),
 status TEXT NOT NULL CHECK(status IN('sending','succeeded','unknown')),
 error_code TEXT NOT NULL DEFAULT '' CHECK(error_code IN('','provider_failed','cancelled','configuration_changed','expired','invalid_output')),
 send_consumed_at TIMESTAMPTZ NOT NULL,deadline_at TIMESTAMPTZ NOT NULL CHECK(deadline_at=send_consumed_at+interval '90 seconds'),completed_at TIMESTAMPTZ,
 CHECK((status='sending' AND completed_at IS NULL AND error_code='') OR (status='succeeded' AND completed_at IS NOT NULL AND error_code='') OR (status='unknown' AND completed_at IS NOT NULL AND error_code<>'')),
 FOREIGN KEY(intent_id,tenant_id,subject_id) REFERENCES career_embedding_intents(id,tenant_id,subject_id) ON DELETE CASCADE,
 UNIQUE(tenant_id,subject_id,request_key)
);

CREATE FUNCTION career_embedding_intent_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (to_jsonb(NEW)-ARRAY['consumed_at','run_id'])<>(to_jsonb(OLD)-ARRAY['consumed_at','run_id']) OR
  OLD.consumed_at IS NOT NULL OR NEW.consumed_at IS NULL OR NEW.run_id IS NULL OR NEW.consumed_at>=NEW.expires_at OR NEW.consumed_at<NEW.created_at
 THEN RAISE EXCEPTION 'private embedding intent immutable or expired'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_embedding_intent_guard BEFORE UPDATE ON career_embedding_intents FOR EACH ROW EXECUTE FUNCTION career_embedding_intent_guard();
CREATE FUNCTION career_embedding_run_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN;
BEGIN
 IF TG_OP='UPDATE' THEN
  IF (to_jsonb(NEW)-ARRAY['status','error_code','completed_at'])<>(to_jsonb(OLD)-ARRAY['status','error_code','completed_at']) OR OLD.status<>'sending' OR NEW.status='sending' OR NEW.completed_at<OLD.send_consumed_at
  THEN RAISE EXCEPTION 'private embedding run transition invalid'; END IF;
 ELSE
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %1$I.career_embedding_intents i LEFT JOIN %1$I.career_model_credentials c ON c.tenant_id=i.tenant_id AND c.subject_id=i.subject_id AND c.model_id=i.model_id WHERE i.id=$1 AND i.tenant_id=$2 AND i.subject_id=$3 AND i.run_id=$4 AND i.consumed_at=$5 AND i.model_id=$6 AND i.model_digest=$7 AND i.credential_revision=COALESCE(c.revision,0) AND c.mode IS DISTINCT FROM ''blocked'')',TG_TABLE_SCHEMA)
   INTO valid USING NEW.intent_id,NEW.tenant_id,NEW.subject_id,NEW.id,NEW.send_consumed_at,NEW.model_id,NEW.model_digest;
  IF NOT valid OR NEW.status<>'sending' THEN RAISE EXCEPTION 'private embedding send requires consumed consent'; END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_embedding_run_guard BEFORE INSERT OR UPDATE ON career_embedding_runs FOR EACH ROW EXECUTE FUNCTION career_embedding_run_guard();
CREATE TRIGGER career_preferences_send_guard BEFORE INSERT OR UPDATE ON career_embedding_runs FOR EACH ROW EXECUTE FUNCTION career_preferences_send_guard('embedding','send_consumed_at');

-- 157 invalidates owner BM25 corpora, not source bindings. Vector material has
-- its own consent parent, so invalidate that parent on the same identity changes.
-- Possible-delivery reservations remain independent of this content cleanup.
CREATE FUNCTION career_embedding_member_changed() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' OR (NEW.id,NEW.user_id,NEW.tenant_id,NEW.updated_at,NEW.status) IS DISTINCT FROM (OLD.id,OLD.user_id,OLD.tenant_id,OLD.updated_at,OLD.status) THEN
  EXECUTE format('DELETE FROM %I.career_embedding_intents WHERE tenant_id=$1 AND subject_id=$2',TG_TABLE_SCHEMA) USING OLD.tenant_id,'web_user:'||OLD.user_id;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_embedding_member_changed AFTER UPDATE OR DELETE ON tenant_members FOR EACH ROW EXECUTE FUNCTION career_embedding_member_changed();
CREATE FUNCTION career_embedding_user_changed() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' OR (NEW.id,NEW.updated_at,NEW.is_active,NEW.deleted_at) IS DISTINCT FROM (OLD.id,OLD.updated_at,OLD.is_active,OLD.deleted_at) THEN
  EXECUTE format('DELETE FROM %I.career_embedding_intents WHERE subject_id=$1',TG_TABLE_SCHEMA) USING 'web_user:'||OLD.id;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_embedding_user_changed AFTER UPDATE OR DELETE ON users FOR EACH ROW EXECUTE FUNCTION career_embedding_user_changed();
CREATE FUNCTION career_embedding_tenant_changed() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.id IS DISTINCT FROM OLD.id OR NEW.status IS DISTINCT FROM 'active' OR NEW.deleted_at IS NOT NULL THEN
  EXECUTE format('DELETE FROM %I.career_embedding_intents WHERE tenant_id=$1',TG_TABLE_SCHEMA) USING OLD.id;
 END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_embedding_tenant_changed AFTER UPDATE ON tenants FOR EACH ROW EXECUTE FUNCTION career_embedding_tenant_changed();

-- Native-capable PostgreSQL owns real pgvector values. Ordinary PostgreSQL
-- retains consent/budget schema but the service remains unavailable; no array,
-- shared KB, in-memory or synthetic vector fallback is created.
DO $$ DECLARE owner_schema TEXT:=current_schema(); BEGIN
 IF to_regnamespace('career_private') IS NOT NULL AND to_regtype('public.vector') IS NOT NULL AND EXISTS(SELECT 1 FROM pg_extension WHERE extname='vector') THEN
  EXECUTE format('CREATE TABLE career_private.embedding_vectors (
   tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,policy_id UUID NOT NULL,generation BIGINT NOT NULL,
   model_digest CHAR(64) NOT NULL,intent_id UUID NOT NULL,dimensions INTEGER NOT NULL,
   span_start INTEGER NOT NULL CHECK(span_start>=0 AND span_start%%448=0),span_end INTEGER NOT NULL CHECK(span_end>span_start AND span_end-span_start<=512),
   chunk_sha256 CHAR(64) NOT NULL CHECK(chunk_sha256 ~ ''^[0-9a-f]{64}$''),
   embedding public.vector NOT NULL CHECK(public.vector_dims(embedding)=dimensions AND public.vector_norm(embedding)>0),
   PRIMARY KEY(tenant_id,subject_id,policy_id,generation,model_digest,span_start),
   FOREIGN KEY(intent_id,tenant_id,subject_id,policy_id,generation,model_digest,dimensions)
    REFERENCES %I.career_embedding_intents(id,tenant_id,subject_id,policy_id,generation,model_digest,dimensions) ON DELETE CASCADE
  )',owner_schema);
  EXECUTE 'REVOKE ALL ON TABLE career_private.embedding_vectors FROM PUBLIC';
 END IF;
END $$;
CREATE FUNCTION career_embedding_vector_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN;
BEGIN
 IF TG_OP='UPDATE' THEN RAISE EXCEPTION 'private source vector immutable'; END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %1$I.career_embedding_intents i JOIN %1$I.career_embedding_runs r ON r.intent_id=i.id WHERE i.id=$1 AND r.status=''sending'' AND r.deadline_at>clock_timestamp() AND $2 IN(SELECT value::integer FROM jsonb_array_elements_text(i.span_starts)) AND $3=LEAST($2+512,i.text_runes))',TG_ARGV[0])
  INTO valid USING NEW.intent_id,NEW.span_start,NEW.span_end;
 IF NOT valid THEN RAISE EXCEPTION 'private source vector requires live consent batch'; END IF;
 RETURN NEW;
END $$;
DO $$ BEGIN
 IF to_regclass('career_private.embedding_vectors') IS NOT NULL THEN
  EXECUTE format('CREATE TRIGGER career_embedding_vector_guard BEFORE INSERT OR UPDATE ON career_private.embedding_vectors FOR EACH ROW EXECUTE FUNCTION %I.career_embedding_vector_guard(%L)',current_schema(),current_schema());
 END IF;
END $$;
REVOKE ALL ON TABLE career_embedding_intents,career_embedding_runs FROM PUBLIC;

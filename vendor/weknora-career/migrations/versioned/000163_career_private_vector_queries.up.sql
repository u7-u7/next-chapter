CREATE TABLE career_vector_queries (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 model_id VARCHAR(256) NOT NULL,model_digest CHAR(64) NOT NULL CHECK(model_digest ~ '^[0-9a-f]{64}$'),
 credential_revision BIGINT NOT NULL CHECK(credential_revision>=0),credential_binding VARCHAR(64) NOT NULL,
 CHECK((credential_revision=0 AND credential_binding='') OR (credential_revision>0 AND credential_binding ~ '^[0-9a-f]{64}$')),
 provider VARCHAR(256) NOT NULL,model_name VARCHAR(256) NOT NULL,destination TEXT NOT NULL,
 query_text TEXT NOT NULL CHECK(octet_length(query_text) BETWEEN 1 AND 4096 AND length(btrim(query_text))>0),
 mode TEXT NOT NULL CHECK(mode IN('vector','hybrid')),top_k INTEGER NOT NULL CHECK(top_k BETWEEN 1 AND 20),
 dimensions INTEGER NOT NULL CHECK(dimensions BETWEEN 1 AND 4096),source_count INTEGER NOT NULL CHECK(source_count BETWEEN 1 AND 20),
 status TEXT NOT NULL CHECK(status IN('awaiting_consent','sending','succeeded','unknown')),
 error_code TEXT NOT NULL DEFAULT '' CHECK(error_code IN('','provider_failed','cancelled','configuration_changed','expired','invalid_output')),
 created_at TIMESTAMPTZ NOT NULL,expires_at TIMESTAMPTZ NOT NULL CHECK(expires_at=created_at+interval '5 minutes'),
 send_consumed_at TIMESTAMPTZ,deadline_at TIMESTAMPTZ,completed_at TIMESTAMPTZ,request_key CHAR(64),
 CHECK((status='awaiting_consent' AND send_consumed_at IS NULL AND deadline_at IS NULL AND completed_at IS NULL AND request_key IS NULL AND error_code='') OR
  (status='sending' AND send_consumed_at IS NOT NULL AND deadline_at=send_consumed_at+interval '90 seconds' AND completed_at IS NULL AND request_key ~ '^[0-9a-f]{64}$' AND error_code='') OR
  (status IN('succeeded','unknown') AND send_consumed_at IS NOT NULL AND deadline_at=send_consumed_at+interval '90 seconds' AND completed_at>=send_consumed_at AND request_key ~ '^[0-9a-f]{64}$' AND ((status='succeeded' AND error_code='') OR(status='unknown' AND error_code<>'')))),
 UNIQUE(id,tenant_id,subject_id),UNIQUE(id,tenant_id,subject_id,model_digest,dimensions),UNIQUE(tenant_id,subject_id,request_key)
);
CREATE INDEX career_vector_queries_owner ON career_vector_queries(tenant_id,subject_id,created_at DESC,id);
CREATE TABLE career_vector_query_sources (
 query_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,policy_id UUID NOT NULL,generation BIGINT NOT NULL CHECK(generation=1),
 PRIMARY KEY(query_id,policy_id),
 FOREIGN KEY(query_id,tenant_id,subject_id) REFERENCES career_vector_queries(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(policy_id,generation,tenant_id,subject_id) REFERENCES career_native_source_bindings(policy_id,generation,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE FUNCTION career_vector_query_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN;actual_count INTEGER;
BEGIN
 IF (to_jsonb(NEW)-ARRAY['status','error_code','send_consumed_at','deadline_at','completed_at','request_key'])<>(to_jsonb(OLD)-ARRAY['status','error_code','send_consumed_at','deadline_at','completed_at','request_key']) THEN RAISE EXCEPTION 'private query immutable';END IF;
 IF OLD.status='awaiting_consent' THEN
  IF NEW.status<>'sending' OR NEW.send_consumed_at>=OLD.expires_at OR NEW.send_consumed_at<OLD.created_at THEN RAISE EXCEPTION 'private query consent expired';END IF;
  EXECUTE format('SELECT count(*) FROM %I.career_vector_query_sources WHERE query_id=$1',TG_TABLE_SCHEMA) INTO actual_count USING NEW.id;
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %1$I.career_model_credentials c WHERE c.tenant_id=$1 AND c.subject_id=$2 AND c.model_id=$3 AND (c.revision<>$4 OR c.mode=''blocked'')) OR ($4<>0 AND NOT EXISTS(SELECT 1 FROM %1$I.career_model_credentials c WHERE c.tenant_id=$1 AND c.subject_id=$2 AND c.model_id=$3))',TG_TABLE_SCHEMA)
   INTO valid USING NEW.tenant_id,NEW.subject_id,NEW.model_id,NEW.credential_revision;
  IF valid OR actual_count<>NEW.source_count THEN RAISE EXCEPTION 'private query credential or sources changed';END IF;
 ELSIF OLD.status='sending' THEN
  IF NEW.status NOT IN('succeeded','unknown') OR NEW.send_consumed_at<>OLD.send_consumed_at OR NEW.deadline_at<>OLD.deadline_at OR NEW.request_key<>OLD.request_key THEN RAISE EXCEPTION 'private query transition invalid';END IF;
 ELSE RAISE EXCEPTION 'private query result immutable';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_vector_query_guard BEFORE UPDATE ON career_vector_queries FOR EACH ROW EXECUTE FUNCTION career_vector_query_guard();
CREATE TRIGGER career_preferences_send_guard BEFORE UPDATE ON career_vector_queries FOR EACH ROW EXECUTE FUNCTION career_preferences_send_guard('embedding','send_consumed_at');
CREATE FUNCTION career_vector_query_source_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN;actual_count INTEGER;
BEGIN
 IF TG_OP='UPDATE' THEN RAISE EXCEPTION 'private query source immutable';END IF;
 EXECUTE format('SELECT status=''awaiting_consent'' FROM %I.career_vector_queries WHERE id=$1 AND tenant_id=$2 AND subject_id=$3',TG_TABLE_SCHEMA) INTO valid USING NEW.query_id,NEW.tenant_id,NEW.subject_id;
 EXECUTE format('SELECT count(*) FROM %I.career_vector_query_sources WHERE query_id=$1',TG_TABLE_SCHEMA) INTO actual_count USING NEW.query_id;
 IF valid IS DISTINCT FROM true OR actual_count>=20 THEN RAISE EXCEPTION 'private query source admission invalid';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_vector_query_source_guard BEFORE INSERT OR UPDATE ON career_vector_query_sources FOR EACH ROW EXECUTE FUNCTION career_vector_query_source_guard();
CREATE FUNCTION career_vector_query_source_deleted() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 -- A single revoked dependency invalidates the whole query and its text/vector,
 -- rather than silently shrinking the selection approved by the user.
 EXECUTE format('DELETE FROM %I.career_vector_queries WHERE id=$1',TG_TABLE_SCHEMA) USING OLD.query_id;RETURN OLD;
END $$;
CREATE TRIGGER career_vector_query_source_deleted AFTER DELETE ON career_vector_query_sources FOR EACH ROW EXECUTE FUNCTION career_vector_query_source_deleted();
CREATE FUNCTION career_vector_query_identity_changed() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_TABLE_NAME='tenant_members' THEN
  IF TG_OP='DELETE' OR (NEW.id,NEW.user_id,NEW.tenant_id,NEW.updated_at,NEW.status) IS DISTINCT FROM (OLD.id,OLD.user_id,OLD.tenant_id,OLD.updated_at,OLD.status) THEN
   EXECUTE format('DELETE FROM %I.career_vector_queries WHERE tenant_id=$1 AND subject_id=$2',TG_TABLE_SCHEMA) USING OLD.tenant_id,'web_user:'||OLD.user_id;
  END IF;
 ELSIF TG_TABLE_NAME='users' THEN
  IF TG_OP='DELETE' OR (NEW.id,NEW.updated_at,NEW.is_active,NEW.deleted_at) IS DISTINCT FROM (OLD.id,OLD.updated_at,OLD.is_active,OLD.deleted_at) THEN
   EXECUTE format('DELETE FROM %I.career_vector_queries WHERE subject_id=$1',TG_TABLE_SCHEMA) USING 'web_user:'||OLD.id;
  END IF;
 ELSE
  IF NEW.id IS DISTINCT FROM OLD.id OR NEW.status IS DISTINCT FROM 'active' OR NEW.deleted_at IS NOT NULL THEN EXECUTE format('DELETE FROM %I.career_vector_queries WHERE tenant_id=$1',TG_TABLE_SCHEMA) USING OLD.id;END IF;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD;END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_vector_query_identity_changed AFTER UPDATE OR DELETE ON tenant_members FOR EACH ROW EXECUTE FUNCTION career_vector_query_identity_changed();
CREATE TRIGGER career_vector_query_identity_changed AFTER UPDATE OR DELETE ON users FOR EACH ROW EXECUTE FUNCTION career_vector_query_identity_changed();
CREATE TRIGGER career_vector_query_identity_changed AFTER UPDATE ON tenants FOR EACH ROW EXECUTE FUNCTION career_vector_query_identity_changed();

CREATE FUNCTION career_query_vector_guard() RETURNS trigger LANGUAGE plpgsql AS $$ DECLARE valid BOOLEAN;BEGIN
 IF TG_OP='UPDATE' THEN RAISE EXCEPTION 'private query vector immutable';END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_vector_queries WHERE id=$1 AND status=''sending'' AND deadline_at>clock_timestamp())',TG_ARGV[0]) INTO valid USING NEW.query_id;
 IF NOT valid THEN RAISE EXCEPTION 'private query vector requires live send';END IF;RETURN NEW;
END $$;
DO $$ BEGIN
 IF to_regclass('career_private.embedding_vectors') IS NOT NULL THEN
  EXECUTE format('CREATE TABLE career_private.query_vectors (
   query_id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,model_digest CHAR(64) NOT NULL,dimensions INTEGER NOT NULL,
   embedding public.vector NOT NULL CHECK(public.vector_dims(embedding)=dimensions AND public.vector_norm(embedding)>0),
   FOREIGN KEY(query_id,tenant_id,subject_id,model_digest,dimensions) REFERENCES %I.career_vector_queries(id,tenant_id,subject_id,model_digest,dimensions) ON DELETE CASCADE)',current_schema());
  EXECUTE format('CREATE TRIGGER career_query_vector_guard BEFORE INSERT OR UPDATE ON career_private.query_vectors FOR EACH ROW EXECUTE FUNCTION %I.career_query_vector_guard(%L)',current_schema(),current_schema());
  EXECUTE 'REVOKE ALL ON TABLE career_private.query_vectors FROM PUBLIC';
 END IF;
END $$;
REVOKE ALL ON TABLE career_vector_queries,career_vector_query_sources FROM PUBLIC;

ALTER TABLE career_model_request_reservations DROP CONSTRAINT career_model_request_reservations_operation_check;
ALTER TABLE career_model_request_reservations ADD CONSTRAINT career_model_request_reservations_operation_check CHECK(operation IN('composition','interview','roadmap','embedding','answer'));
CREATE TABLE career_answers (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 question TEXT NOT NULL CHECK(octet_length(question) BETWEEN 1 AND 4096),
 retrieval_mode TEXT NOT NULL CHECK(retrieval_mode IN('keyword','vector','hybrid')),retrieval_query_id UUID,
 evidence_json BYTEA NOT NULL CHECK(octet_length(evidence_json) BETWEEN 2 AND 262144),messages_json BYTEA NOT NULL CHECK(octet_length(messages_json) BETWEEN 2 AND 131072),
 source_count INTEGER NOT NULL CHECK(source_count BETWEEN 0 AND 10),
 model_id VARCHAR(256) NOT NULL,model_digest CHAR(64) NOT NULL CHECK(model_digest ~ '^[0-9a-f]{64}$'),
 credential_revision BIGINT NOT NULL CHECK(credential_revision>=0),credential_binding VARCHAR(64) NOT NULL,
 CHECK((credential_revision=0 AND credential_binding='') OR(credential_revision>0 AND credential_binding ~ '^[0-9a-f]{64}$')),
 provider VARCHAR(256) NOT NULL,model_name VARCHAR(256) NOT NULL,destination TEXT NOT NULL,
 payload_digest CHAR(64) NOT NULL CHECK(payload_digest ~ '^[0-9a-f]{64}$'),evidence_digest CHAR(64) NOT NULL CHECK(evidence_digest ~ '^[0-9a-f]{64}$'),protocol_digest CHAR(64) NOT NULL CHECK(protocol_digest ~ '^[0-9a-f]{64}$'),
 status TEXT NOT NULL CHECK(status IN('awaiting_consent','sending','succeeded','unknown','cancelled','no_evidence')),
 error_code TEXT NOT NULL DEFAULT '' CHECK(error_code IN('','provider_failed','cancelled','configuration_changed','expired','invalid_output')),
 created_at TIMESTAMPTZ NOT NULL,expires_at TIMESTAMPTZ NOT NULL CHECK(expires_at=created_at+interval '5 minutes'),
 send_consumed_at TIMESTAMPTZ,deadline_at TIMESTAMPTZ,completed_at TIMESTAMPTZ,lease_token UUID,request_key CHAR(64),
 output_json BYTEA CHECK(octet_length(output_json) BETWEEN 2 AND 32768),
 CHECK((retrieval_mode='keyword' AND retrieval_query_id IS NULL) OR(retrieval_mode IN('vector','hybrid') AND retrieval_query_id IS NOT NULL)),
 CHECK((send_consumed_at IS NULL AND deadline_at IS NULL AND lease_token IS NULL AND request_key IS NULL) OR(send_consumed_at>=created_at AND deadline_at=send_consumed_at+interval '90 seconds' AND lease_token IS NOT NULL AND request_key ~ '^[0-9a-f]{64}$')),
 CHECK((status='awaiting_consent' AND source_count>0 AND send_consumed_at IS NULL AND completed_at IS NULL AND output_json IS NULL AND error_code='') OR
 (status='no_evidence' AND source_count=0 AND send_consumed_at IS NULL AND completed_at=created_at AND output_json IS NOT NULL AND error_code='') OR
 (status='sending' AND send_consumed_at IS NOT NULL AND completed_at IS NULL AND output_json IS NULL AND error_code='') OR
 (status='succeeded' AND send_consumed_at IS NOT NULL AND completed_at>=send_consumed_at AND output_json IS NOT NULL AND error_code='') OR
 (status='unknown' AND send_consumed_at IS NOT NULL AND completed_at>=send_consumed_at AND output_json IS NULL AND error_code<>'') OR
 (status='cancelled' AND completed_at>=created_at AND output_json IS NULL AND error_code='cancelled')),
 UNIQUE(id,tenant_id,subject_id),UNIQUE(tenant_id,subject_id,request_key)
);
CREATE INDEX career_answers_owner ON career_answers(tenant_id,subject_id,created_at DESC,id);
CREATE TABLE career_answer_sources (
 answer_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,policy_id UUID NOT NULL,generation BIGINT NOT NULL CHECK(generation=1),
 PRIMARY KEY(answer_id,policy_id),
 FOREIGN KEY(answer_id,tenant_id,subject_id) REFERENCES career_answers(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(policy_id,generation,tenant_id,subject_id) REFERENCES career_native_source_bindings(policy_id,generation,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE TABLE career_answer_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL,request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),
 answer_id UUID REFERENCES career_answers(id) ON DELETE SET NULL,PRIMARY KEY(tenant_id,subject_id,request_key)
);
CREATE FUNCTION career_answer_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE actual_count INTEGER;valid BOOLEAN;
BEGIN
 IF TG_OP='INSERT' THEN
  IF NEW.status NOT IN('awaiting_consent','no_evidence') THEN RAISE EXCEPTION 'private answer initial state invalid';END IF;RETURN NEW;
 END IF;
 IF (to_jsonb(NEW)-ARRAY['status','error_code','send_consumed_at','deadline_at','completed_at','lease_token','request_key','output_json'])<>(to_jsonb(OLD)-ARRAY['status','error_code','send_consumed_at','deadline_at','completed_at','lease_token','request_key','output_json']) THEN RAISE EXCEPTION 'private answer immutable';END IF;
 IF OLD.status='awaiting_consent' THEN
  IF NEW.status NOT IN('sending','cancelled') THEN RAISE EXCEPTION 'private answer transition invalid';END IF;
  IF NEW.status='sending' THEN
   IF NEW.send_consumed_at>=OLD.expires_at OR NEW.send_consumed_at<OLD.created_at THEN RAISE EXCEPTION 'private answer consent expired';END IF;
   EXECUTE format('SELECT count(*) FROM %I.career_answer_sources WHERE answer_id=$1',TG_TABLE_SCHEMA) INTO actual_count USING NEW.id;
   EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_answer_receipts WHERE tenant_id=$1 AND subject_id=$2 AND request_key=$3 AND answer_id=$4)',TG_TABLE_SCHEMA) INTO valid USING NEW.tenant_id,NEW.subject_id,NEW.request_key,NEW.id;
   IF actual_count<>NEW.source_count OR valid IS DISTINCT FROM true THEN RAISE EXCEPTION 'private answer consent dependencies changed';END IF;
  END IF;
 ELSIF OLD.status='sending' THEN
  IF NEW.status NOT IN('succeeded','unknown','cancelled') OR NEW.send_consumed_at<>OLD.send_consumed_at OR NEW.deadline_at<>OLD.deadline_at OR NEW.lease_token<>OLD.lease_token OR NEW.request_key<>OLD.request_key THEN RAISE EXCEPTION 'private answer completion invalid';END IF;
 ELSE RAISE EXCEPTION 'private answer terminal';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_answer_guard BEFORE INSERT OR UPDATE ON career_answers FOR EACH ROW EXECUTE FUNCTION career_answer_guard();
CREATE TRIGGER career_preferences_send_guard BEFORE UPDATE ON career_answers FOR EACH ROW EXECUTE FUNCTION career_preferences_send_guard('answer','send_consumed_at');
CREATE FUNCTION career_answer_source_guard() RETURNS trigger LANGUAGE plpgsql AS $$ DECLARE valid BOOLEAN;BEGIN
 IF TG_OP='UPDATE' THEN RAISE EXCEPTION 'private answer dependency immutable';END IF;
 EXECUTE format('SELECT status=''awaiting_consent'' FROM %I.career_answers WHERE id=$1 AND tenant_id=$2 AND subject_id=$3',TG_TABLE_SCHEMA) INTO valid USING NEW.answer_id,NEW.tenant_id,NEW.subject_id;
 IF valid IS DISTINCT FROM true THEN RAISE EXCEPTION 'private answer dependency denied';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_answer_source_guard BEFORE INSERT OR UPDATE ON career_answer_sources FOR EACH ROW EXECUTE FUNCTION career_answer_source_guard();
CREATE FUNCTION career_answer_source_deleted() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 EXECUTE format('DELETE FROM %I.career_answers WHERE id=$1',TG_TABLE_SCHEMA) USING OLD.answer_id;RETURN OLD;
END $$;
CREATE TRIGGER career_answer_source_deleted AFTER DELETE ON career_answer_sources FOR EACH ROW EXECUTE FUNCTION career_answer_source_deleted();
CREATE FUNCTION career_answer_receipt_guard() RETURNS trigger LANGUAGE plpgsql AS $$ DECLARE valid BOOLEAN;BEGIN
 IF TG_OP='UPDATE' THEN
  IF (NEW.tenant_id,NEW.subject_id,NEW.request_key) IS DISTINCT FROM (OLD.tenant_id,OLD.subject_id,OLD.request_key) OR NEW.answer_id IS NOT NULL THEN RAISE EXCEPTION 'private answer receipt immutable';END IF;
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_answers WHERE id=$1)',TG_TABLE_SCHEMA) INTO valid USING OLD.answer_id;
  IF valid THEN RAISE EXCEPTION 'private answer receipt retained';END IF;RETURN NEW;
 ELSIF TG_OP='DELETE' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.tenants WHERE id=$1)',TG_TABLE_SCHEMA) INTO valid USING OLD.tenant_id;
  IF valid THEN RAISE EXCEPTION 'private answer receipt retained';END IF;RETURN OLD;
 END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_answers WHERE id=$1 AND tenant_id=$2 AND subject_id=$3 AND status=''awaiting_consent'')',TG_TABLE_SCHEMA) INTO valid USING NEW.answer_id,NEW.tenant_id,NEW.subject_id;
 IF valid IS DISTINCT FROM true THEN RAISE EXCEPTION 'private answer receipt owner invalid';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_answer_receipt_guard BEFORE INSERT OR UPDATE OR DELETE ON career_answer_receipts FOR EACH ROW EXECUTE FUNCTION career_answer_receipt_guard();
CREATE FUNCTION career_answer_identity_changed() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_TABLE_NAME='tenant_members' THEN
  IF TG_OP='DELETE' OR (NEW.id,NEW.user_id,NEW.tenant_id,NEW.updated_at,NEW.status) IS DISTINCT FROM (OLD.id,OLD.user_id,OLD.tenant_id,OLD.updated_at,OLD.status) THEN EXECUTE format('DELETE FROM %I.career_answers WHERE tenant_id=$1 AND subject_id=$2',TG_TABLE_SCHEMA) USING OLD.tenant_id,'web_user:'||OLD.user_id;END IF;
 ELSIF TG_TABLE_NAME='users' THEN
  IF TG_OP='DELETE' OR (NEW.id,NEW.updated_at,NEW.is_active,NEW.deleted_at) IS DISTINCT FROM (OLD.id,OLD.updated_at,OLD.is_active,OLD.deleted_at) THEN EXECUTE format('DELETE FROM %I.career_answers WHERE subject_id=$1',TG_TABLE_SCHEMA) USING 'web_user:'||OLD.id;END IF;
 ELSE
  IF NEW.id IS DISTINCT FROM OLD.id OR NEW.status IS DISTINCT FROM 'active' OR NEW.deleted_at IS NOT NULL THEN EXECUTE format('DELETE FROM %I.career_answers WHERE tenant_id=$1',TG_TABLE_SCHEMA) USING OLD.id;END IF;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD;END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_answer_identity_changed AFTER UPDATE OR DELETE ON tenant_members FOR EACH ROW EXECUTE FUNCTION career_answer_identity_changed();
CREATE TRIGGER career_answer_identity_changed AFTER UPDATE OR DELETE ON users FOR EACH ROW EXECUTE FUNCTION career_answer_identity_changed();
CREATE TRIGGER career_answer_identity_changed AFTER UPDATE ON tenants FOR EACH ROW EXECUTE FUNCTION career_answer_identity_changed();
REVOKE ALL ON TABLE career_answers,career_answer_sources,career_answer_receipts FROM PUBLIC;

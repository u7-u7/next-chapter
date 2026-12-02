-- Research shares the same per-owner UTC budget as every other model operation.
ALTER TABLE career_model_request_reservations DROP CONSTRAINT career_model_request_reservations_operation_check;
ALTER TABLE career_model_request_reservations ADD CONSTRAINT career_model_request_reservations_operation_check CHECK(operation IN('composition','interview','roadmap','embedding','answer','agent'));
CREATE TABLE career_agent_sessions (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 question TEXT NOT NULL CHECK(octet_length(question) BETWEEN 1 AND 4096),model_id VARCHAR(256) NOT NULL,
 source_count INTEGER NOT NULL CHECK(source_count BETWEEN 1 AND 20),revision BIGINT NOT NULL CHECK(revision>0),head_step_id UUID,
 status TEXT NOT NULL CHECK(status IN('open','sending','tool_pending','answered','insufficient_evidence','unknown','cancelled')),
 base_state_json BYTEA NOT NULL CHECK(octet_length(base_state_json) BETWEEN 2 AND 1048576),state_json BYTEA NOT NULL CHECK(octet_length(state_json) BETWEEN 2 AND 1048576),
 created_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL CHECK(updated_at>=created_at),
 UNIQUE(id,tenant_id,subject_id),UNIQUE(id,tenant_id,subject_id,model_id)
);
CREATE INDEX career_agent_sessions_owner ON career_agent_sessions(tenant_id,subject_id,created_at DESC,id);
CREATE TABLE career_agent_steps (
 id UUID PRIMARY KEY,session_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 session_revision BIGINT NOT NULL CHECK(session_revision>1),number INTEGER NOT NULL CHECK(number BETWEEN 1 AND 8),
 snapshot_json BYTEA NOT NULL CHECK(octet_length(snapshot_json) BETWEEN 2 AND 1048576),messages_json BYTEA NOT NULL CHECK(octet_length(messages_json) BETWEEN 2 AND 1048576),
 model_id VARCHAR(256) NOT NULL,model_digest CHAR(64) NOT NULL CHECK(model_digest ~ '^[0-9a-f]{64}$'),
 credential_revision BIGINT NOT NULL CHECK(credential_revision>=0),credential_binding VARCHAR(64) NOT NULL,
 CHECK((credential_revision=0 AND credential_binding='') OR(credential_revision>0 AND credential_binding ~ '^[0-9a-f]{64}$')),
 provider VARCHAR(256) NOT NULL,model_name VARCHAR(256) NOT NULL,destination TEXT NOT NULL,
 payload_digest CHAR(64) NOT NULL CHECK(payload_digest ~ '^[0-9a-f]{64}$'),evidence_digest CHAR(64) NOT NULL CHECK(evidence_digest ~ '^[0-9a-f]{64}$'),protocol_digest CHAR(64) NOT NULL CHECK(protocol_digest ~ '^[0-9a-f]{64}$'),
 status TEXT NOT NULL CHECK(status IN('awaiting_consent','sending','tool_pending','succeeded','unknown','cancelled')),
 error_code TEXT NOT NULL DEFAULT '' CHECK(error_code IN('','provider_failed','cancelled','configuration_changed','expired','invalid_output')),
 outcome TEXT NOT NULL DEFAULT '' CHECK(outcome IN('','success','unavailable')),
 created_at TIMESTAMPTZ NOT NULL,expires_at TIMESTAMPTZ NOT NULL CHECK(expires_at=created_at+interval '5 minutes'),
 send_consumed_at TIMESTAMPTZ,deadline_at TIMESTAMPTZ,completed_at TIMESTAMPTZ,lease_token UUID,request_key CHAR(64),
 output_json BYTEA CHECK(octet_length(output_json) BETWEEN 2 AND 32768),observed_json BYTEA CHECK(octet_length(observed_json) BETWEEN 2 AND 1048576),
 CHECK((send_consumed_at IS NULL AND deadline_at IS NULL AND lease_token IS NULL AND request_key IS NULL) OR(send_consumed_at>=created_at AND deadline_at=send_consumed_at+interval '90 seconds' AND lease_token IS NOT NULL AND request_key ~ '^[0-9a-f]{64}$')),
 CHECK((status='awaiting_consent' AND send_consumed_at IS NULL AND completed_at IS NULL AND output_json IS NULL AND observed_json IS NULL AND outcome='' AND error_code='') OR
 (status='sending' AND send_consumed_at IS NOT NULL AND completed_at IS NULL AND output_json IS NULL AND observed_json IS NULL AND outcome='' AND error_code='') OR
 (status='tool_pending' AND send_consumed_at IS NOT NULL AND completed_at IS NULL AND output_json IS NOT NULL AND observed_json IS NULL AND outcome='' AND error_code='') OR
 (status='succeeded' AND send_consumed_at IS NOT NULL AND completed_at>=send_consumed_at AND output_json IS NOT NULL AND error_code='' AND ((outcome='' AND observed_json IS NULL) OR(outcome<>'' AND observed_json IS NOT NULL))) OR
 (status='unknown' AND send_consumed_at IS NOT NULL AND completed_at>=send_consumed_at AND observed_json IS NULL AND outcome='' AND error_code<>'') OR
 (status='cancelled' AND completed_at>=created_at AND observed_json IS NULL AND outcome='' AND error_code='cancelled')),
 FOREIGN KEY(session_id,tenant_id,subject_id,model_id) REFERENCES career_agent_sessions(id,tenant_id,subject_id,model_id) ON DELETE CASCADE,
 UNIQUE(id,session_id,tenant_id,subject_id),UNIQUE(tenant_id,subject_id,request_key)
);
CREATE UNIQUE INDEX career_agent_observation_sequence ON career_agent_steps(session_id,number) WHERE status='succeeded';
ALTER TABLE career_agent_sessions ADD CONSTRAINT career_agent_head_owner FOREIGN KEY(head_step_id,id,tenant_id,subject_id) REFERENCES career_agent_steps(id,session_id,tenant_id,subject_id) DEFERRABLE INITIALLY DEFERRED;
-- Removing any pinned source invalidates the whole private transcript. Nonce
-- receipts intentionally survive content deletion, with only their FK erased.
CREATE TABLE career_agent_sources (
 session_id UUID NOT NULL,policy_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,generation BIGINT NOT NULL CHECK(generation=1),PRIMARY KEY(session_id,policy_id),
 FOREIGN KEY(session_id,tenant_id,subject_id) REFERENCES career_agent_sessions(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(policy_id,generation,tenant_id,subject_id) REFERENCES career_native_source_bindings(policy_id,generation,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE TABLE career_agent_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL,request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),step_id UUID REFERENCES career_agent_steps(id) ON DELETE SET NULL,PRIMARY KEY(tenant_id,subject_id,request_key)
);
-- Head/revision changes happen only at preview and observation boundaries;
-- accepting the model action alone must never authorize the next model turn.
CREATE FUNCTION career_agent_session_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='INSERT' THEN IF NEW.status<>'open' OR NEW.revision<>1 OR NEW.head_step_id IS NOT NULL OR NEW.base_state_json<>NEW.state_json THEN RAISE EXCEPTION 'private research initial state invalid';END IF;RETURN NEW;END IF;
 IF (to_jsonb(NEW)-ARRAY['status','state_json','revision','head_step_id','updated_at'])<>(to_jsonb(OLD)-ARRAY['status','state_json','revision','head_step_id','updated_at']) OR NEW.updated_at<OLD.updated_at THEN RAISE EXCEPTION 'private research session immutable';END IF;
 IF OLD.status='open' THEN
  IF NEW.status='open' THEN IF NEW.revision<>OLD.revision+1 OR NEW.head_step_id IS NULL OR NEW.head_step_id IS NOT DISTINCT FROM OLD.head_step_id OR NEW.state_json<>OLD.state_json THEN RAISE EXCEPTION 'private research preview invalid';END IF;
  ELSIF NEW.status='sending' THEN IF NEW.revision<>OLD.revision OR NEW.head_step_id IS DISTINCT FROM OLD.head_step_id OR NEW.state_json<>OLD.state_json THEN RAISE EXCEPTION 'private research send invalid';END IF;
  ELSIF NEW.status='cancelled' THEN IF NEW.revision<>OLD.revision+1 OR NEW.head_step_id IS DISTINCT FROM OLD.head_step_id OR NEW.state_json<>OLD.state_json THEN RAISE EXCEPTION 'private research cancel invalid';END IF;
  ELSE RAISE EXCEPTION 'private research transition invalid';END IF;
 ELSIF OLD.status IN('sending','tool_pending') THEN
  IF NEW.head_step_id IS DISTINCT FROM OLD.head_step_id THEN RAISE EXCEPTION 'private research head immutable during execution';END IF;
  IF OLD.status='sending' AND NEW.status='tool_pending' THEN IF NEW.revision<>OLD.revision OR NEW.state_json<>OLD.state_json THEN RAISE EXCEPTION 'private research model receipt invalid';END IF;
  ELSIF OLD.status='tool_pending' AND NEW.status='open' THEN IF NEW.revision<>OLD.revision+1 THEN RAISE EXCEPTION 'private research observation invalid';END IF;
  ELSIF NEW.status IN('answered','insufficient_evidence','unknown','cancelled') THEN IF NEW.revision<>OLD.revision+1 OR NEW.state_json<>OLD.state_json THEN RAISE EXCEPTION 'private research completion invalid';END IF;
  ELSE RAISE EXCEPTION 'private research transition invalid';END IF;
 ELSE RAISE EXCEPTION 'private research terminal';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_agent_session_guard BEFORE INSERT OR UPDATE ON career_agent_sessions FOR EACH ROW EXECUTE FUNCTION career_agent_session_guard();
CREATE FUNCTION career_agent_step_guard() RETURNS trigger LANGUAGE plpgsql AS $$ DECLARE valid BOOLEAN;actual_count INTEGER;BEGIN
 IF TG_OP='INSERT' THEN
  EXECUTE format('SELECT status=''open'' AND revision+1=$4 FROM %I.career_agent_sessions WHERE id=$1 AND tenant_id=$2 AND subject_id=$3',TG_TABLE_SCHEMA) INTO valid USING NEW.session_id,NEW.tenant_id,NEW.subject_id,NEW.session_revision;
  IF NEW.status<>'awaiting_consent' OR valid IS DISTINCT FROM true THEN RAISE EXCEPTION 'private research step admission invalid';END IF;RETURN NEW;
 END IF;
 IF (to_jsonb(NEW)-ARRAY['status','error_code','send_consumed_at','deadline_at','completed_at','lease_token','request_key','output_json','observed_json','outcome'])<>(to_jsonb(OLD)-ARRAY['status','error_code','send_consumed_at','deadline_at','completed_at','lease_token','request_key','output_json','observed_json','outcome']) THEN RAISE EXCEPTION 'private research step immutable';END IF;
 EXECUTE format('SELECT head_step_id=$4 AND revision=$5 FROM %I.career_agent_sessions WHERE id=$1 AND tenant_id=$2 AND subject_id=$3',TG_TABLE_SCHEMA) INTO valid USING NEW.session_id,NEW.tenant_id,NEW.subject_id,NEW.id,NEW.session_revision;
 IF valid IS DISTINCT FROM true THEN RAISE EXCEPTION 'private research step head expired';END IF;
 IF OLD.status='awaiting_consent' THEN
  IF NEW.status NOT IN('sending','cancelled') THEN RAISE EXCEPTION 'private research consent transition invalid';END IF;
  IF NEW.status='sending' THEN
   EXECUTE format('SELECT count(*) FROM %I.career_agent_sources WHERE session_id=$1',TG_TABLE_SCHEMA) INTO actual_count USING NEW.session_id;
   EXECUTE format('SELECT source_count=$2 FROM %I.career_agent_sessions WHERE id=$1',TG_TABLE_SCHEMA) INTO valid USING NEW.session_id,actual_count;
   IF valid IS DISTINCT FROM true OR NEW.send_consumed_at>=OLD.expires_at OR NEW.send_consumed_at<OLD.created_at THEN RAISE EXCEPTION 'private research consent dependencies invalid';END IF;
   EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_agent_receipts WHERE tenant_id=$1 AND subject_id=$2 AND request_key=$3 AND step_id=$4)',TG_TABLE_SCHEMA) INTO valid USING NEW.tenant_id,NEW.subject_id,NEW.request_key,NEW.id;
   IF valid IS DISTINCT FROM true THEN RAISE EXCEPTION 'private research nonce missing';END IF;
  ELSIF NEW.send_consumed_at IS NOT NULL THEN RAISE EXCEPTION 'private research unconsumed cancel invalid';END IF;
 ELSIF OLD.status IN('sending','tool_pending') THEN
  IF NEW.status NOT IN('tool_pending','succeeded','unknown','cancelled') OR OLD.status='tool_pending' AND NEW.status='tool_pending' OR NEW.send_consumed_at<>OLD.send_consumed_at OR NEW.deadline_at<>OLD.deadline_at OR NEW.lease_token<>OLD.lease_token OR NEW.request_key<>OLD.request_key OR OLD.output_json IS NOT NULL AND NEW.output_json IS DISTINCT FROM OLD.output_json THEN RAISE EXCEPTION 'private research step completion invalid';END IF;
 ELSE RAISE EXCEPTION 'private research step terminal';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_agent_step_guard BEFORE INSERT OR UPDATE ON career_agent_steps FOR EACH ROW EXECUTE FUNCTION career_agent_step_guard();
CREATE TRIGGER career_preferences_send_guard BEFORE UPDATE ON career_agent_steps FOR EACH ROW EXECUTE FUNCTION career_preferences_send_guard('agent','send_consumed_at');
CREATE FUNCTION career_agent_source_guard() RETURNS trigger LANGUAGE plpgsql AS $$ DECLARE valid BOOLEAN;BEGIN
 IF TG_OP='UPDATE' THEN RAISE EXCEPTION 'private research source immutable';END IF;
 EXECUTE format('SELECT revision=1 AND head_step_id IS NULL AND status=''open'' FROM %I.career_agent_sessions WHERE id=$1 AND tenant_id=$2 AND subject_id=$3',TG_TABLE_SCHEMA) INTO valid USING NEW.session_id,NEW.tenant_id,NEW.subject_id;
 IF valid IS DISTINCT FROM true THEN RAISE EXCEPTION 'private research source expansion denied';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_agent_source_guard BEFORE INSERT OR UPDATE ON career_agent_sources FOR EACH ROW EXECUTE FUNCTION career_agent_source_guard();
CREATE FUNCTION career_agent_source_deleted() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN EXECUTE format('DELETE FROM %I.career_agent_sessions WHERE id=$1',TG_TABLE_SCHEMA) USING OLD.session_id;RETURN OLD;END $$;
CREATE TRIGGER career_agent_source_deleted AFTER DELETE ON career_agent_sources FOR EACH ROW EXECUTE FUNCTION career_agent_source_deleted();
CREATE FUNCTION career_agent_receipt_guard() RETURNS trigger LANGUAGE plpgsql AS $$ DECLARE valid BOOLEAN;BEGIN
 IF TG_OP='UPDATE' THEN
  IF (NEW.tenant_id,NEW.subject_id,NEW.request_key) IS DISTINCT FROM (OLD.tenant_id,OLD.subject_id,OLD.request_key) OR NEW.step_id IS NOT NULL THEN RAISE EXCEPTION 'private research receipt immutable';END IF;
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_agent_steps WHERE id=$1)',TG_TABLE_SCHEMA) INTO valid USING OLD.step_id;IF valid THEN RAISE EXCEPTION 'private research receipt retained';END IF;RETURN NEW;
 ELSIF TG_OP='DELETE' THEN EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.tenants WHERE id=$1)',TG_TABLE_SCHEMA) INTO valid USING OLD.tenant_id;IF valid THEN RAISE EXCEPTION 'private research receipt retained';END IF;RETURN OLD;
 END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_agent_steps WHERE id=$1 AND tenant_id=$2 AND subject_id=$3 AND status=''awaiting_consent'')',TG_TABLE_SCHEMA) INTO valid USING NEW.step_id,NEW.tenant_id,NEW.subject_id;
 IF valid IS DISTINCT FROM true THEN RAISE EXCEPTION 'private research receipt owner invalid';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_agent_receipt_guard BEFORE INSERT OR UPDATE OR DELETE ON career_agent_receipts FOR EACH ROW EXECUTE FUNCTION career_agent_receipt_guard();
CREATE FUNCTION career_agent_identity_changed() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_TABLE_NAME='tenant_members' THEN
  IF TG_OP='DELETE' OR (NEW.id,NEW.user_id,NEW.tenant_id,NEW.updated_at,NEW.status) IS DISTINCT FROM (OLD.id,OLD.user_id,OLD.tenant_id,OLD.updated_at,OLD.status) THEN EXECUTE format('DELETE FROM %I.career_agent_sessions WHERE tenant_id=$1 AND subject_id=$2',TG_TABLE_SCHEMA) USING OLD.tenant_id,'web_user:'||OLD.user_id;END IF;
 ELSIF TG_TABLE_NAME='users' THEN
  IF TG_OP='DELETE' OR (NEW.id,NEW.updated_at,NEW.is_active,NEW.deleted_at) IS DISTINCT FROM (OLD.id,OLD.updated_at,OLD.is_active,OLD.deleted_at) THEN EXECUTE format('DELETE FROM %I.career_agent_sessions WHERE subject_id=$1',TG_TABLE_SCHEMA) USING 'web_user:'||OLD.id;END IF;
 ELSE
  IF NEW.id IS DISTINCT FROM OLD.id OR NEW.status IS DISTINCT FROM 'active' OR NEW.deleted_at IS NOT NULL THEN EXECUTE format('DELETE FROM %I.career_agent_sessions WHERE tenant_id=$1',TG_TABLE_SCHEMA) USING OLD.id;END IF;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD;END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_agent_identity_changed AFTER UPDATE OR DELETE ON tenant_members FOR EACH ROW EXECUTE FUNCTION career_agent_identity_changed();
CREATE TRIGGER career_agent_identity_changed AFTER UPDATE OR DELETE ON users FOR EACH ROW EXECUTE FUNCTION career_agent_identity_changed();
CREATE TRIGGER career_agent_identity_changed AFTER UPDATE ON tenants FOR EACH ROW EXECUTE FUNCTION career_agent_identity_changed();
REVOKE ALL ON TABLE career_agent_sessions,career_agent_steps,career_agent_sources,career_agent_receipts FROM PUBLIC;

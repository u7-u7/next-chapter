-- An outbox must survive canonical/source/identity deletion. No body or key is stored here.
ALTER TABLE career_model_request_reservations DROP CONSTRAINT career_model_request_reservations_operation_check;
ALTER TABLE career_model_request_reservations ADD CONSTRAINT career_model_request_reservations_operation_check CHECK(operation IN('composition','interview','roadmap','embedding','answer','agent','openviking_projection'));
CREATE TABLE career_memory_projection_intents (
 id UUID PRIMARY KEY, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 memory_id UUID NOT NULL, memory_revision BIGINT NOT NULL CHECK(memory_revision BETWEEN 2 AND 100), body_sha256 CHAR(64) NOT NULL CHECK(body_sha256 ~ '^[0-9a-f]{64}$'),
 purpose TEXT NOT NULL CHECK(purpose IN('interview_practice','learning_plan','career_coaching')), use_until TIMESTAMPTZ NOT NULL,
 recipient_digest CHAR(64) NOT NULL CHECK(recipient_digest ~ '^[0-9a-f]{64}$'), destination TEXT NOT NULL CHECK(length(destination) BETWEEN 1 AND 2048),
 membership_id BIGINT NOT NULL, membership_updated_at TIMESTAMPTZ NOT NULL, user_updated_at TIMESTAMPTZ NOT NULL,
 created_at TIMESTAMPTZ NOT NULL, expires_at TIMESTAMPTZ NOT NULL, consumed_at TIMESTAMPTZ, request_key CHAR(64), projection_id UUID,
 UNIQUE(id,tenant_id,subject_id), CHECK(expires_at>created_at AND expires_at<=created_at+interval '5 minutes'), CHECK(use_until>created_at AND use_until<=created_at+interval '720 hours'),
 CHECK((consumed_at IS NULL AND request_key IS NULL AND projection_id IS NULL) OR (consumed_at IS NOT NULL AND request_key IS NOT NULL AND request_key ~ '^[0-9a-f]{64}$' AND projection_id IS NOT NULL))
);
CREATE INDEX career_projection_intent_owner ON career_memory_projection_intents(tenant_id,subject_id,created_at,id);
CREATE TABLE career_memory_projections (
 id UUID PRIMARY KEY, intent_id UUID NOT NULL UNIQUE, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 memory_id UUID NOT NULL, memory_revision BIGINT NOT NULL CHECK(memory_revision BETWEEN 2 AND 100), body_sha256 CHAR(64) NOT NULL CHECK(body_sha256 ~ '^[0-9a-f]{64}$'),
 purpose TEXT NOT NULL CHECK(purpose IN('interview_practice','learning_plan','career_coaching')), use_until TIMESTAMPTZ NOT NULL,
 recipient_digest CHAR(64) NOT NULL CHECK(recipient_digest ~ '^[0-9a-f]{64}$'), destination TEXT NOT NULL CHECK(length(destination) BETWEEN 1 AND 2048),
 model_id VARCHAR(256) NOT NULL CHECK(model_id='openviking:'||recipient_digest),
 membership_id BIGINT NOT NULL, membership_updated_at TIMESTAMPTZ NOT NULL, user_updated_at TIMESTAMPTZ NOT NULL,
 request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'), created_at TIMESTAMPTZ NOT NULL, retired_at TIMESTAMPTZ,
 send_started_at TIMESTAMPTZ, send_token UUID, acknowledged_at TIMESTAMPTZ, ready_at TIMESTAMPTZ,
 cleanup_state TEXT NOT NULL DEFAULT 'none' CHECK(cleanup_state IN('none','pending','observed_absent','verified')),
 lease_token UUID, lease_until TIMESTAMPTZ, lease_settled BOOLEAN NOT NULL DEFAULT false, attempts BIGINT NOT NULL DEFAULT 0 CHECK(attempts>=0), next_check_at TIMESTAMPTZ NOT NULL,
 error_code TEXT NOT NULL DEFAULT '' CHECK(error_code IN('','write_unknown','cleanup_unavailable','recipient_unavailable','canonical_unavailable','capacity_limit')),
 UNIQUE(id,tenant_id,subject_id), UNIQUE(tenant_id,subject_id,request_key),
 FOREIGN KEY(intent_id,tenant_id,subject_id) REFERENCES career_memory_projection_intents(id,tenant_id,subject_id),
 CHECK(use_until>created_at AND use_until<=created_at+interval '720 hours'),
 CHECK((send_started_at IS NULL AND send_token IS NULL AND acknowledged_at IS NULL AND ready_at IS NULL) OR (send_started_at IS NOT NULL AND send_token IS NOT NULL)),
 CHECK((lease_token IS NULL AND lease_until IS NULL AND NOT lease_settled) OR (lease_token IS NOT NULL AND lease_until IS NOT NULL)), CHECK(NOT lease_settled OR acknowledged_at IS NOT NULL),
 CHECK((retired_at IS NULL AND cleanup_state='none') OR (retired_at IS NOT NULL AND cleanup_state<>'none'))
);
CREATE UNIQUE INDEX career_projection_current_purpose ON career_memory_projections(tenant_id,subject_id,memory_id,purpose) WHERE retired_at IS NULL;
CREATE INDEX career_projection_work ON career_memory_projections(next_check_at,id) WHERE cleanup_state<>'verified';
CREATE INDEX career_projection_memory ON career_memory_projections(memory_id,tenant_id,subject_id);
ALTER TABLE career_memory_projection_intents ADD CONSTRAINT career_projection_intent_result FOREIGN KEY(projection_id,tenant_id,subject_id) REFERENCES career_memory_projections(id,tenant_id,subject_id);

CREATE FUNCTION career_projection_intent_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' THEN
  IF OLD.consumed_at IS NOT NULL OR OLD.expires_at>clock_timestamp() THEN RAISE EXCEPTION 'projection consent receipts retained';END IF;RETURN OLD;
 END IF;
 IF (to_jsonb(NEW)-ARRAY['consumed_at','request_key','projection_id']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['consumed_at','request_key','projection_id']) OR OLD.consumed_at IS NOT NULL OR NEW.consumed_at IS NULL OR NEW.request_key IS NULL OR NEW.projection_id IS NULL OR NEW.consumed_at>=OLD.expires_at OR NEW.consumed_at<OLD.created_at THEN RAISE EXCEPTION 'projection intent immutable or expired';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_projection_intent_guard BEFORE UPDATE OR DELETE ON career_memory_projection_intents FOR EACH ROW EXECUTE FUNCTION career_projection_intent_guard();
CREATE FUNCTION career_projection_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'projection cleanup and consent retained';END IF;
 IF (to_jsonb(NEW)-ARRAY['retired_at','send_started_at','send_token','acknowledged_at','ready_at','cleanup_state','lease_token','lease_until','lease_settled','attempts','next_check_at','error_code']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['retired_at','send_started_at','send_token','acknowledged_at','ready_at','cleanup_state','lease_token','lease_until','lease_settled','attempts','next_check_at','error_code']) THEN RAISE EXCEPTION 'projection identity immutable';END IF;
 IF OLD.retired_at IS NOT NULL AND NEW.retired_at IS DISTINCT FROM OLD.retired_at OR OLD.send_started_at IS NOT NULL AND (NEW.send_started_at IS DISTINCT FROM OLD.send_started_at OR NEW.send_token IS DISTINCT FROM OLD.send_token) OR OLD.acknowledged_at IS NOT NULL AND NEW.acknowledged_at IS DISTINCT FROM OLD.acknowledged_at THEN RAISE EXCEPTION 'projection authorization irreversible';END IF;
 IF OLD.send_started_at IS NULL AND NEW.send_started_at IS NOT NULL AND (NEW.retired_at IS NOT NULL OR NEW.use_until<=clock_timestamp() OR NEW.lease_until IS NULL OR NEW.lease_until<=clock_timestamp() OR NEW.send_token IS DISTINCT FROM NEW.lease_token) THEN RAISE EXCEPTION 'projection send requires live authorization';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_projection_guard BEFORE UPDATE OR DELETE ON career_memory_projections FOR EACH ROW EXECUTE FUNCTION career_projection_guard();
CREATE TRIGGER career_preferences_send_guard BEFORE UPDATE ON career_memory_projections FOR EACH ROW EXECUTE FUNCTION career_preferences_send_guard('openviking_projection','send_started_at');

-- Creation and intent consumption are one transaction with reciprocal FKs.
-- Defer the complete consent check until both rows have reached their final form.
CREATE FUNCTION career_projection_consent_link() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE target UUID; valid BOOLEAN;
BEGIN
 IF TG_TABLE_NAME='career_memory_projections' THEN target:=NEW.id;ELSE target:=NEW.projection_id;END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %1$I.career_memory_projections p JOIN %1$I.career_memory_projection_intents i ON i.id=p.intent_id AND i.projection_id=p.id AND i.tenant_id=p.tenant_id AND i.subject_id=p.subject_id WHERE p.id=$1 AND i.consumed_at IS NOT NULL AND p.created_at=i.consumed_at AND (p.memory_id,p.memory_revision,p.body_sha256,p.purpose,p.use_until,p.recipient_digest,p.destination,p.membership_id,p.membership_updated_at,p.user_updated_at,p.request_key) IS NOT DISTINCT FROM (i.memory_id,i.memory_revision,i.body_sha256,i.purpose,i.use_until,i.recipient_digest,i.destination,i.membership_id,i.membership_updated_at,i.user_updated_at,i.request_key))',TG_TABLE_SCHEMA) INTO valid USING target;
 IF NOT valid THEN RAISE EXCEPTION 'projection requires exact consumed consent';END IF;RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER career_projection_consent_link AFTER INSERT ON career_memory_projections DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION career_projection_consent_link();
CREATE CONSTRAINT TRIGGER career_projection_consumed_link AFTER UPDATE ON career_memory_projection_intents DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION career_projection_consent_link();

CREATE FUNCTION career_projection_retire() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_TABLE_NAME='career_memories' THEN
  EXECUTE format('UPDATE %I.career_memory_projections SET retired_at=COALESCE(retired_at,clock_timestamp()),cleanup_state=CASE WHEN cleanup_state=''verified'' THEN ''verified'' ELSE ''pending'' END,next_check_at=clock_timestamp() WHERE memory_id=$1 AND tenant_id=$2 AND subject_id=$3',TG_TABLE_SCHEMA) USING OLD.id,OLD.tenant_id,OLD.subject_id;
 ELSIF TG_TABLE_NAME='users' THEN
  EXECUTE format('UPDATE %I.career_memory_projections SET retired_at=COALESCE(retired_at,clock_timestamp()),cleanup_state=CASE WHEN cleanup_state=''verified'' THEN ''verified'' ELSE ''pending'' END,next_check_at=clock_timestamp() WHERE subject_id=$1',TG_TABLE_SCHEMA) USING 'web_user:'||OLD.id;
 ELSIF TG_TABLE_NAME='career_preferences' THEN
  EXECUTE format('UPDATE %I.career_memory_projections SET retired_at=COALESCE(retired_at,clock_timestamp()),cleanup_state=CASE WHEN cleanup_state=''verified'' THEN ''verified'' ELSE ''pending'' END,next_check_at=clock_timestamp() WHERE tenant_id=$1 AND subject_id=$2',TG_TABLE_SCHEMA) USING OLD.tenant_id,OLD.subject_id;
 ELSIF TG_TABLE_NAME='tenant_members' THEN
  EXECUTE format('UPDATE %I.career_memory_projections SET retired_at=COALESCE(retired_at,clock_timestamp()),cleanup_state=CASE WHEN cleanup_state=''verified'' THEN ''verified'' ELSE ''pending'' END,next_check_at=clock_timestamp() WHERE tenant_id=$1 AND subject_id=$2',TG_TABLE_SCHEMA) USING OLD.tenant_id,'web_user:'||OLD.user_id;
 ELSE
  EXECUTE format('UPDATE %I.career_memory_projections SET retired_at=COALESCE(retired_at,clock_timestamp()),cleanup_state=CASE WHEN cleanup_state=''verified'' THEN ''verified'' ELSE ''pending'' END,next_check_at=clock_timestamp() WHERE tenant_id=$1',TG_TABLE_SCHEMA) USING OLD.id;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD;END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_projection_memory_edit AFTER UPDATE OF current_revision ON career_memories FOR EACH ROW WHEN (NEW.current_revision IS DISTINCT FROM OLD.current_revision) EXECUTE FUNCTION career_projection_retire();
CREATE TRIGGER career_projection_memory_delete BEFORE DELETE ON career_memories FOR EACH ROW EXECUTE FUNCTION career_projection_retire();
CREATE TRIGGER career_projection_user_change AFTER UPDATE ON users FOR EACH ROW WHEN (NEW.updated_at IS DISTINCT FROM OLD.updated_at OR NEW.is_active IS DISTINCT FROM OLD.is_active OR NEW.deleted_at IS DISTINCT FROM OLD.deleted_at) EXECUTE FUNCTION career_projection_retire();
CREATE TRIGGER career_projection_user_delete BEFORE DELETE ON users FOR EACH ROW EXECUTE FUNCTION career_projection_retire();
CREATE TRIGGER career_projection_member_change AFTER UPDATE ON tenant_members FOR EACH ROW WHEN (NEW.updated_at IS DISTINCT FROM OLD.updated_at OR NEW.status IS DISTINCT FROM OLD.status OR NEW.deleted_at IS DISTINCT FROM OLD.deleted_at) EXECUTE FUNCTION career_projection_retire();
CREATE TRIGGER career_projection_member_delete BEFORE DELETE ON tenant_members FOR EACH ROW EXECUTE FUNCTION career_projection_retire();
CREATE TRIGGER career_projection_tenant_change AFTER UPDATE ON tenants FOR EACH ROW WHEN (NEW.status IS DISTINCT FROM OLD.status OR NEW.deleted_at IS DISTINCT FROM OLD.deleted_at) EXECUTE FUNCTION career_projection_retire();
CREATE TRIGGER career_projection_tenant_delete BEFORE DELETE ON tenants FOR EACH ROW EXECUTE FUNCTION career_projection_retire();
CREATE TRIGGER career_projection_privacy_off AFTER UPDATE OF allow_model_transmission ON career_preferences FOR EACH ROW WHEN (OLD.allow_model_transmission AND NOT NEW.allow_model_transmission) EXECUTE FUNCTION career_projection_retire();
REVOKE ALL ON TABLE career_memory_projection_intents,career_memory_projections FROM PUBLIC;
REVOKE ALL ON FUNCTION career_projection_intent_guard(),career_projection_guard(),career_projection_retire(),career_projection_consent_link() FROM PUBLIC;

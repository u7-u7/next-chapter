-- Recall query transmission has its own bounded, separately consumed consent.
-- Only query text and selected immutable projection IDs are stored; no memory body.
ALTER TABLE career_model_request_reservations DROP CONSTRAINT career_model_request_reservations_operation_check;
ALTER TABLE career_model_request_reservations ADD CONSTRAINT career_model_request_reservations_operation_check CHECK(operation IN('composition','interview','roadmap','embedding','answer','agent','openviking_projection','openviking_recall'));
CREATE TABLE career_memory_recalls (
 id UUID PRIMARY KEY, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 query_text TEXT NOT NULL CHECK(length(btrim(query_text)) BETWEEN 1 AND 1000 AND octet_length(query_text)<=4096),
 purpose TEXT NOT NULL CHECK(purpose IN('interview_practice','learning_plan','career_coaching')), top_k INTEGER NOT NULL CHECK(top_k BETWEEN 1 AND 5), source_count INTEGER NOT NULL CHECK(source_count BETWEEN 1 AND 5),
 recipient_digest CHAR(64) NOT NULL CHECK(recipient_digest ~ '^[0-9a-f]{64}$'), destination TEXT NOT NULL CHECK(length(destination) BETWEEN 1 AND 2048), model_id VARCHAR(256) NOT NULL CHECK(model_id='openviking:'||recipient_digest),
 membership_id BIGINT NOT NULL, membership_updated_at TIMESTAMPTZ NOT NULL, user_updated_at TIMESTAMPTZ NOT NULL,
 status TEXT NOT NULL CHECK(status IN('awaiting_consent','sending','succeeded','unknown')), error_code TEXT NOT NULL DEFAULT '' CHECK(error_code IN('','provider_failed','cancelled','configuration_changed','invalid_output','expired','context_changed')),
 candidates JSONB NOT NULL DEFAULT '[]'::jsonb CHECK(jsonb_typeof(candidates)='array' AND jsonb_array_length(candidates)<=5),
 created_at TIMESTAMPTZ NOT NULL, expires_at TIMESTAMPTZ NOT NULL CHECK(expires_at=created_at+interval '5 minutes'), send_consumed_at TIMESTAMPTZ, deadline_at TIMESTAMPTZ, request_key CHAR(64),
 UNIQUE(id,tenant_id,subject_id), UNIQUE(tenant_id,subject_id,request_key),
 CHECK((status='awaiting_consent' AND send_consumed_at IS NULL AND deadline_at IS NULL AND request_key IS NULL AND error_code='') OR (status<>'awaiting_consent' AND send_consumed_at IS NOT NULL AND deadline_at IS NOT NULL AND request_key IS NOT NULL AND request_key ~ '^[0-9a-f]{64}$' AND deadline_at>send_consumed_at AND deadline_at<=send_consumed_at+interval '20 seconds' AND deadline_at<=expires_at)),
 CHECK(status='succeeded' OR candidates='[]'::jsonb)
);
CREATE INDEX career_recall_owner ON career_memory_recalls(tenant_id,subject_id,created_at DESC,id);
CREATE INDEX career_recall_expiry ON career_memory_recalls(expires_at,id);
CREATE TABLE career_memory_recall_selections (
 query_id UUID NOT NULL, projection_id UUID NOT NULL, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 PRIMARY KEY(query_id,projection_id),
 FOREIGN KEY(query_id,tenant_id,subject_id) REFERENCES career_memory_recalls(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(projection_id,tenant_id,subject_id) REFERENCES career_memory_projections(id,tenant_id,subject_id)
);
CREATE INDEX career_recall_projection ON career_memory_recall_selections(projection_id,query_id);
CREATE FUNCTION career_recall_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (to_jsonb(NEW)-ARRAY['status','error_code','candidates','send_consumed_at','deadline_at','request_key']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['status','error_code','candidates','send_consumed_at','deadline_at','request_key']) THEN RAISE EXCEPTION 'recall consent immutable';END IF;
 IF OLD.status IN('succeeded','unknown') OR (OLD.send_consumed_at IS NOT NULL AND (NEW.send_consumed_at IS DISTINCT FROM OLD.send_consumed_at OR NEW.deadline_at IS DISTINCT FROM OLD.deadline_at OR NEW.request_key IS DISTINCT FROM OLD.request_key)) THEN RAISE EXCEPTION 'recall send and terminal facts immutable';END IF;
 IF OLD.status='awaiting_consent' AND (NEW.status<>'sending' OR NEW.send_consumed_at IS NULL OR NEW.expires_at<=clock_timestamp() OR NEW.deadline_at<=clock_timestamp()) THEN RAISE EXCEPTION 'recall needs live explicit consumption';END IF;
 IF OLD.status='sending' AND NEW.status NOT IN('succeeded','unknown') THEN RAISE EXCEPTION 'recall terminal transition invalid';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_recall_guard BEFORE UPDATE ON career_memory_recalls FOR EACH ROW EXECUTE FUNCTION career_recall_guard();
CREATE TRIGGER career_preferences_send_guard BEFORE UPDATE ON career_memory_recalls FOR EACH ROW EXECUTE FUNCTION career_preferences_send_guard('openviking_recall','send_consumed_at');
CREATE FUNCTION career_recall_selection_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE present BOOLEAN;
BEGIN
 IF TG_OP='INSERT' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_memory_recalls WHERE id=$1 AND status=''awaiting_consent'')',TG_TABLE_SCHEMA) INTO present USING NEW.query_id;
  IF NOT present THEN RAISE EXCEPTION 'recall selection frozen';END IF;RETURN NEW;
 END IF;
 IF TG_OP='UPDATE' THEN RAISE EXCEPTION 'recall selection immutable';END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_memory_recalls WHERE id=$1)',TG_TABLE_SCHEMA) INTO present USING OLD.query_id;
 IF present THEN RAISE EXCEPTION 'recall selection removed with whole query only';END IF;RETURN OLD;
END $$;
CREATE TRIGGER career_recall_selection_guard BEFORE INSERT OR UPDATE OR DELETE ON career_memory_recall_selections FOR EACH ROW EXECUTE FUNCTION career_recall_selection_guard();
CREATE FUNCTION career_recall_selection_link() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE target UUID; valid BOOLEAN;
BEGIN
 IF TG_TABLE_NAME='career_memory_recalls' THEN target:=NEW.id;ELSE target:=NEW.query_id;END IF;
 EXECUTE format('SELECT NOT EXISTS(SELECT 1 FROM %1$I.career_memory_recalls q WHERE q.id=$1 AND (q.source_count<>(SELECT count(*) FROM %1$I.career_memory_recall_selections s WHERE s.query_id=q.id) OR EXISTS(SELECT 1 FROM %1$I.career_memory_recall_selections s JOIN %1$I.career_memory_projections p ON p.id=s.projection_id WHERE s.query_id=q.id AND (p.retired_at IS NOT NULL OR p.ready_at IS NULL OR p.purpose<>q.purpose OR p.recipient_digest<>q.recipient_digest OR p.use_until<=clock_timestamp()))))',TG_TABLE_SCHEMA) INTO valid USING target;
 IF NOT valid THEN RAISE EXCEPTION 'recall requires exact ready selected grants';END IF;RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER career_recall_selection_link AFTER INSERT ON career_memory_recalls DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION career_recall_selection_link();
CREATE CONSTRAINT TRIGGER career_recall_selected_link AFTER INSERT ON career_memory_recall_selections DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION career_recall_selection_link();
-- Retirement erases query text and candidate facts immediately, while the
-- independent budget ledger remains a possible-delivery fact.
CREATE FUNCTION career_recall_projection_purge() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 EXECUTE format('DELETE FROM %1$I.career_memory_recalls q USING %1$I.career_memory_recall_selections s WHERE q.id=s.query_id AND s.projection_id=$1',TG_TABLE_SCHEMA) USING NEW.id;
 RETURN NEW;
END $$;
CREATE TRIGGER career_recall_projection_purge AFTER UPDATE OF retired_at ON career_memory_projections FOR EACH ROW WHEN(OLD.retired_at IS NULL AND NEW.retired_at IS NOT NULL) EXECUTE FUNCTION career_recall_projection_purge();
CREATE FUNCTION career_recall_owner_purge() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_TABLE_NAME='users' THEN
  EXECUTE format('DELETE FROM %I.career_memory_recalls WHERE subject_id=$1',TG_TABLE_SCHEMA) USING 'web_user:'||OLD.id;
 ELSIF TG_TABLE_NAME='tenant_members' THEN
  EXECUTE format('DELETE FROM %I.career_memory_recalls WHERE tenant_id=$1 AND subject_id=$2',TG_TABLE_SCHEMA) USING OLD.tenant_id,'web_user:'||OLD.user_id;
 ELSIF TG_TABLE_NAME='career_preferences' THEN
  EXECUTE format('DELETE FROM %I.career_memory_recalls WHERE tenant_id=$1 AND subject_id=$2',TG_TABLE_SCHEMA) USING OLD.tenant_id,OLD.subject_id;
 ELSE
  EXECUTE format('DELETE FROM %I.career_memory_recalls WHERE tenant_id=$1',TG_TABLE_SCHEMA) USING OLD.id;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD;END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_recall_user_change AFTER UPDATE ON users FOR EACH ROW WHEN(NEW.updated_at IS DISTINCT FROM OLD.updated_at OR NEW.is_active IS DISTINCT FROM OLD.is_active OR NEW.deleted_at IS DISTINCT FROM OLD.deleted_at) EXECUTE FUNCTION career_recall_owner_purge();
CREATE TRIGGER career_recall_user_delete BEFORE DELETE ON users FOR EACH ROW EXECUTE FUNCTION career_recall_owner_purge();
CREATE TRIGGER career_recall_member_change AFTER UPDATE ON tenant_members FOR EACH ROW WHEN(NEW.updated_at IS DISTINCT FROM OLD.updated_at OR NEW.status IS DISTINCT FROM OLD.status OR NEW.deleted_at IS DISTINCT FROM OLD.deleted_at) EXECUTE FUNCTION career_recall_owner_purge();
CREATE TRIGGER career_recall_member_delete BEFORE DELETE ON tenant_members FOR EACH ROW EXECUTE FUNCTION career_recall_owner_purge();
CREATE TRIGGER career_recall_tenant_change AFTER UPDATE ON tenants FOR EACH ROW WHEN(NEW.status IS DISTINCT FROM OLD.status OR NEW.deleted_at IS DISTINCT FROM OLD.deleted_at) EXECUTE FUNCTION career_recall_owner_purge();
CREATE TRIGGER career_recall_tenant_delete BEFORE DELETE ON tenants FOR EACH ROW EXECUTE FUNCTION career_recall_owner_purge();
CREATE TRIGGER career_recall_privacy_off AFTER UPDATE OF allow_model_transmission ON career_preferences FOR EACH ROW WHEN(OLD.allow_model_transmission AND NOT NEW.allow_model_transmission) EXECUTE FUNCTION career_recall_owner_purge();
REVOKE ALL ON TABLE career_memory_recalls,career_memory_recall_selections FROM PUBLIC;
REVOKE ALL ON FUNCTION career_recall_guard(),career_recall_selection_guard(),career_recall_selection_link(),career_recall_projection_purge(),career_recall_owner_purge() FROM PUBLIC;

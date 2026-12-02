-- Nonrolling. Live execution is a separate provenance ledger, not manual import.
LOCK TABLE career_evaluation_datasets,career_evaluation_snapshots,career_model_request_reservations IN ACCESS EXCLUSIVE MODE;
ALTER TABLE career_model_request_reservations DROP CONSTRAINT career_model_request_reservations_operation_check;
ALTER TABLE career_model_request_reservations ADD CONSTRAINT career_model_request_reservations_operation_check CHECK(operation IN('composition','interview','roadmap','embedding','answer','agent','openviking_projection','openviking_recall','evaluation_recall'));
CREATE TABLE career_evaluation_runs(
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 dataset_id UUID NOT NULL,dataset_revision BIGINT NOT NULL,
 disclosure JSONB NOT NULL CHECK(jsonb_typeof(disclosure)='object' AND octet_length(disclosure::text)<=4194304),
 payload_digest CHAR(64) NOT NULL CHECK(payload_digest ~ '^[0-9a-f]{64}$'),
 membership_id BIGINT NOT NULL,membership_updated_at TIMESTAMPTZ NOT NULL,user_updated_at TIMESTAMPTZ NOT NULL,
 status TEXT NOT NULL CHECK(status IN('awaiting_consent','queued','running','succeeded','partial','cancelled','failed')),
 safe_code TEXT NOT NULL DEFAULT '' CHECK(safe_code IN('','expired','context_changed','configuration_changed','cancelled','native_failed','capacity_limit')),
 native_status TEXT NOT NULL CHECK(native_status IN('pending','succeeded','failed')),native JSONB,
 created_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL,expires_at TIMESTAMPTZ NOT NULL CHECK(expires_at=created_at+interval '5 minutes'),
 confirmed_at TIMESTAMPTZ,deadline_at TIMESTAMPTZ,lease_token UUID,lease_until TIMESTAMPTZ,
 UNIQUE(id,tenant_id,subject_id),
 FOREIGN KEY(dataset_id,dataset_revision,tenant_id,subject_id) REFERENCES career_evaluation_snapshots(dataset_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK((confirmed_at IS NULL AND deadline_at IS NULL AND status IN('awaiting_consent','cancelled','failed')) OR (confirmed_at IS NOT NULL AND deadline_at>confirmed_at AND deadline_at<=confirmed_at+interval '30 minutes')),
 CHECK((status='running' AND lease_token IS NOT NULL AND lease_until IS NOT NULL AND lease_until<=deadline_at) OR (status<>'running' AND lease_token IS NULL AND lease_until IS NULL)),
 CHECK((native_status='succeeded' AND native IS NOT NULL AND jsonb_typeof(native)='object') OR (native_status<>'succeeded' AND native IS NULL)),
 CHECK(status NOT IN('succeeded','partial') OR native_status='succeeded')
);
CREATE INDEX career_evaluation_run_owner ON career_evaluation_runs(tenant_id,subject_id,dataset_id,created_at DESC,id DESC);
CREATE INDEX career_evaluation_run_pending ON career_evaluation_runs(status,lease_until,id) WHERE status IN('queued','running');
CREATE TABLE career_evaluation_run_cases(
 id UUID PRIMARY KEY,run_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 case_id UUID NOT NULL,position INTEGER NOT NULL CHECK(position BETWEEN 0 AND 49),
 model_id VARCHAR(256) NOT NULL CHECK(model_id ~ '^openviking:[0-9a-f]{64}$'),
 request_digest CHAR(64) NOT NULL CHECK(request_digest ~ '^[0-9a-f]{64}$'),
 status TEXT NOT NULL CHECK(status IN('pending','sending','succeeded','unknown','skipped')),
 safe_code TEXT NOT NULL DEFAULT '' CHECK(safe_code IN('','provider_failed','cancelled','configuration_changed','invalid_output','expired','context_changed','lease_lost','native_failed','capacity_limit')),
 hits JSONB NOT NULL CHECK(jsonb_typeof(hits)='array' AND jsonb_array_length(hits)<=5),
 query_elapsed_ms DOUBLE PRECISION CHECK(query_elapsed_ms>=0 AND query_elapsed_ms<=1800000),
 send_consumed_at TIMESTAMPTZ,deadline_at TIMESTAMPTZ,lease_token UUID,
 UNIQUE(run_id,case_id),UNIQUE(run_id,position),UNIQUE(id,run_id,tenant_id,subject_id),
 FOREIGN KEY(run_id,tenant_id,subject_id) REFERENCES career_evaluation_runs(id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK((status IN('pending','skipped') AND send_consumed_at IS NULL AND deadline_at IS NULL AND lease_token IS NULL) OR (status IN('sending','succeeded','unknown') AND send_consumed_at IS NOT NULL AND deadline_at>send_consumed_at AND deadline_at<=send_consumed_at+interval '20 seconds' AND lease_token IS NOT NULL)),
 CHECK((status='succeeded' AND query_elapsed_ms IS NOT NULL AND safe_code='') OR (status<>'succeeded' AND hits='[]'::jsonb)),
 CHECK(status NOT IN('pending','sending','skipped') OR query_elapsed_ms IS NULL),
 CHECK(status<>'unknown' OR safe_code<>'')
);
CREATE INDEX career_evaluation_run_case_owner ON career_evaluation_run_cases(tenant_id,subject_id,run_id,position);
CREATE TABLE career_evaluation_run_receipts(
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL,request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),
 fingerprint VARCHAR(64) NOT NULL,run_id UUID,
 PRIMARY KEY(tenant_id,subject_id,request_key),
 FOREIGN KEY(run_id,tenant_id,subject_id) REFERENCES career_evaluation_runs(id,tenant_id,subject_id),
 CHECK((run_id IS NULL AND fingerprint='') OR (run_id IS NOT NULL AND fingerprint ~ '^[0-9a-f]{64}$'))
);
CREATE FUNCTION career_evaluation_run_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 UPDATE career_evaluation_run_receipts SET run_id=NULL,fingerprint='' WHERE run_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;RETURN OLD;
END $$;
CREATE TRIGGER career_evaluation_run_tombstone BEFORE DELETE ON career_evaluation_runs FOR EACH ROW EXECUTE FUNCTION career_evaluation_run_tombstone();
CREATE FUNCTION career_evaluation_run_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (to_jsonb(NEW)-ARRAY['status','safe_code','native_status','native','confirmed_at','deadline_at','lease_token','lease_until','updated_at']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['status','safe_code','native_status','native','confirmed_at','deadline_at','lease_token','lease_until','updated_at']) THEN RAISE EXCEPTION 'live evaluation disclosure immutable';END IF;
 IF OLD.status IN('succeeded','partial','cancelled','failed') THEN RAISE EXCEPTION 'live evaluation terminal immutable';END IF;
 IF OLD.confirmed_at IS NOT NULL AND (NEW.confirmed_at IS DISTINCT FROM OLD.confirmed_at OR NEW.deadline_at IS DISTINCT FROM OLD.deadline_at) THEN RAISE EXCEPTION 'live evaluation consent immutable';END IF;
 IF OLD.status='awaiting_consent' AND NEW.status NOT IN('queued','cancelled','failed') THEN RAISE EXCEPTION 'live evaluation explicit consent required';END IF;
 IF OLD.confirmed_at IS NULL AND NEW.confirmed_at IS NOT NULL AND (OLD.status<>'awaiting_consent' OR NEW.status<>'queued' OR OLD.expires_at<=clock_timestamp()) THEN RAISE EXCEPTION 'live evaluation confirmation expired';END IF;
 IF OLD.native_status<>'pending' AND (NEW.native_status IS DISTINCT FROM OLD.native_status OR NEW.native IS DISTINCT FROM OLD.native) THEN RAISE EXCEPTION 'live evaluation native result immutable';END IF;
 IF NEW.status='running' AND (NEW.deadline_at<=clock_timestamp() OR NEW.lease_until<=clock_timestamp()) THEN RAISE EXCEPTION 'live evaluation lease expired';END IF;
 IF OLD.status='running' AND NEW.status='running' AND NEW.lease_token IS DISTINCT FROM OLD.lease_token AND OLD.lease_until>clock_timestamp() THEN RAISE EXCEPTION 'live evaluation lease protected';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_evaluation_run_guard BEFORE UPDATE ON career_evaluation_runs FOR EACH ROW EXECUTE FUNCTION career_evaluation_run_guard();
CREATE FUNCTION career_evaluation_run_case_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE parent career_evaluation_runs%ROWTYPE;
BEGIN
 IF TG_OP='DELETE' THEN
  IF EXISTS(SELECT 1 FROM career_evaluation_runs WHERE id=OLD.run_id) THEN RAISE EXCEPTION 'live evaluation cases removed with run only';END IF;RETURN OLD;
 END IF;
 SELECT * INTO parent FROM career_evaluation_runs WHERE id=NEW.run_id AND tenant_id=NEW.tenant_id AND subject_id=NEW.subject_id;
 IF NOT FOUND THEN RAISE EXCEPTION 'live evaluation case owner invalid';END IF;
 IF TG_OP='INSERT' THEN
  IF parent.status<>'awaiting_consent' OR NEW.status<>'pending' OR NEW.case_id::text IS DISTINCT FROM parent.disclosure->'cases'->NEW.position->>'case_id' OR NEW.model_id<>'openviking:'||(parent.disclosure->>'recipient_digest') THEN RAISE EXCEPTION 'live evaluation initial case invalid';END IF;RETURN NEW;
 END IF;
 IF (to_jsonb(NEW)-ARRAY['status','safe_code','hits','query_elapsed_ms','send_consumed_at','deadline_at','lease_token']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['status','safe_code','hits','query_elapsed_ms','send_consumed_at','deadline_at','lease_token']) THEN RAISE EXCEPTION 'live evaluation case binding immutable';END IF;
 IF OLD.status IN('succeeded','unknown','skipped') THEN RAISE EXCEPTION 'live evaluation case terminal immutable';END IF;
 IF OLD.send_consumed_at IS NOT NULL AND (NEW.send_consumed_at IS DISTINCT FROM OLD.send_consumed_at OR NEW.deadline_at IS DISTINCT FROM OLD.deadline_at OR NEW.lease_token IS DISTINCT FROM OLD.lease_token) THEN RAISE EXCEPTION 'live evaluation send immutable';END IF;
 IF OLD.status='pending' AND NEW.status NOT IN('sending','skipped') OR OLD.status='sending' AND NEW.status NOT IN('succeeded','unknown') THEN RAISE EXCEPTION 'live evaluation case transition invalid';END IF;
 IF NEW.status IN('sending','succeeded') AND (parent.status<>'running' OR parent.native_status<>'succeeded' OR NEW.lease_token IS DISTINCT FROM parent.lease_token OR parent.lease_until<=clock_timestamp() OR parent.deadline_at<=clock_timestamp() OR NEW.deadline_at<=clock_timestamp() OR NEW.deadline_at>parent.deadline_at) THEN RAISE EXCEPTION 'live evaluation publication requires live lease';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_evaluation_run_case_guard BEFORE INSERT OR UPDATE OR DELETE ON career_evaluation_run_cases FOR EACH ROW EXECUTE FUNCTION career_evaluation_run_case_guard();
CREATE TRIGGER career_preferences_send_guard BEFORE UPDATE ON career_evaluation_run_cases FOR EACH ROW EXECUTE FUNCTION career_preferences_send_guard('evaluation_recall','send_consumed_at');
REVOKE ALL ON TABLE career_evaluation_runs,career_evaluation_run_cases,career_evaluation_run_receipts FROM PUBLIC;
REVOKE ALL ON FUNCTION career_evaluation_run_tombstone(),career_evaluation_run_guard(),career_evaluation_run_case_guard() FROM PUBLIC;

-- A partial roster must not masquerade as a completed all-case comparison.
CREATE FUNCTION career_evaluation_run_roster() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE target UUID;valid BOOLEAN;
BEGIN
 IF TG_TABLE_NAME='career_evaluation_runs' THEN target:=NEW.id;ELSE target:=NEW.run_id;END IF;
 SELECT NOT EXISTS(SELECT 1 FROM career_evaluation_runs r WHERE r.id=target AND (jsonb_typeof(r.disclosure->'cases') IS DISTINCT FROM 'array' OR jsonb_array_length(r.disclosure->'cases') NOT BETWEEN 1 AND 50 OR (SELECT count(*) FROM career_evaluation_run_cases c WHERE c.run_id=r.id)<>jsonb_array_length(r.disclosure->'cases'))) INTO valid;
 IF NOT valid THEN RAISE EXCEPTION 'live evaluation exact case roster required';END IF;RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER career_evaluation_run_roster AFTER INSERT ON career_evaluation_runs DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION career_evaluation_run_roster();
CREATE CONSTRAINT TRIGGER career_evaluation_case_roster AFTER INSERT ON career_evaluation_run_cases DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION career_evaluation_run_roster();
REVOKE ALL ON FUNCTION career_evaluation_run_roster() FROM PUBLIC;

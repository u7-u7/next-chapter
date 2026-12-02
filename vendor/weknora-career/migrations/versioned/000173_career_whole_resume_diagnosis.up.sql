-- Nonrolling: stop old API/workers before enabling the new private operation.
ALTER TABLE career_model_request_reservations DROP CONSTRAINT career_model_request_reservations_operation_check;
ALTER TABLE career_model_request_reservations ADD CONSTRAINT career_model_request_reservations_operation_check CHECK(operation IN('composition','interview','roadmap','embedding','answer','agent','openviking_projection','openviking_recall','evaluation_recall','diagnosis'));
ALTER TABLE career_structure_snapshots ADD CONSTRAINT career_structure_snapshot_revision_owner UNIQUE(set_id,revision,tenant_id,subject_id);
CREATE TABLE career_diagnosis_reports (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 document_id UUID NOT NULL,version_id UUID NOT NULL,extraction_run_id UUID NOT NULL,
 structure_id UUID,structure_revision INTEGER,
 basis JSONB NOT NULL CHECK(jsonb_typeof(basis)='object'),
 model JSONB NOT NULL CHECK(jsonb_typeof(model)='object'),model_id TEXT NOT NULL,model_digest CHAR(64) NOT NULL CHECK(model_digest ~ '^[0-9a-f]{64}$'),
 plan JSONB NOT NULL CHECK(jsonb_typeof(plan)='object' AND plan->>'protocol'='career-whole-resume-diagnosis/v1' AND jsonb_typeof(plan->'cores')='array' AND jsonb_array_length(plan->'cores') BETWEEN 1 AND 272 AND jsonb_typeof(plan->'review_cores')='array' AND jsonb_array_length(plan->'review_cores')<=272),
 status TEXT NOT NULL CHECK(status IN('draft','awaiting_consent','queued','running','complete','partial','failed','cancelled','expired')),
 summary TEXT NOT NULL DEFAULT '',review_revision INTEGER NOT NULL DEFAULT 0 CHECK(review_revision BETWEEN 0 AND 50),
 created_at TIMESTAMPTZ NOT NULL,expires_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL,
 membership_id BIGINT NOT NULL,membership_updated_at TIMESTAMPTZ NOT NULL,user_updated_at TIMESTAMPTZ NOT NULL,
 UNIQUE(id,tenant_id,subject_id),
 FOREIGN KEY(version_id,document_id,tenant_id,subject_id) REFERENCES career_document_versions(id,document_id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(extraction_run_id,tenant_id,subject_id) REFERENCES career_extraction_runs(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(extraction_run_id) REFERENCES career_extraction_outputs(run_id) ON DELETE CASCADE,
 FOREIGN KEY(structure_id,structure_revision,tenant_id,subject_id) REFERENCES career_structure_snapshots(set_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK((structure_id IS NULL)=(structure_revision IS NULL)),CHECK(expires_at>created_at AND expires_at<=created_at+interval '7 days'),
 CHECK(basis->>'document_kind'='resume' AND basis->>'document_id'=document_id::text AND basis->>'version_id'=version_id::text AND basis->>'extraction_run_id'=extraction_run_id::text)
);
CREATE INDEX career_diagnosis_report_owner ON career_diagnosis_reports(tenant_id,subject_id,document_id,version_id,created_at DESC,id);
CREATE TABLE career_diagnosis_calls (
 id UUID PRIMARY KEY,report_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,model_id TEXT NOT NULL,
 position INTEGER NOT NULL CHECK(position BETWEEN 0 AND 1086),kind TEXT NOT NULL CHECK(kind IN('leaf','summary')),channel TEXT NOT NULL CHECK(channel IN('original','user_review','aggregate')),
 core JSONB,children JSONB NOT NULL CHECK(jsonb_typeof(children)='array'),
 status TEXT NOT NULL CHECK(status IN('pending','awaiting_consent','queued','leased','sending','succeeded','failed','unknown','cancelled','expired','skipped')),
 safe_code TEXT NOT NULL DEFAULT '',input JSONB,input_digest VARCHAR(64) NOT NULL DEFAULT '',protocol_digest VARCHAR(64) NOT NULL DEFAULT '',result JSONB,byte_size BIGINT NOT NULL DEFAULT 0 CHECK(byte_size BETWEEN 0 AND 16777216),
 created_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL,finished_at TIMESTAMPTZ,confirmed_at TIMESTAMPTZ,consent_expires_at TIMESTAMPTZ,send_consumed_at TIMESTAMPTZ,lease_token UUID,deadline_at TIMESTAMPTZ,
 UNIQUE(id,tenant_id,subject_id),UNIQUE(report_id,position),
 FOREIGN KEY(report_id,tenant_id,subject_id) REFERENCES career_diagnosis_reports(id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK((kind='leaf' AND channel IN('original','user_review') AND core IS NOT NULL AND jsonb_array_length(children)=0) OR(kind='summary' AND channel='aggregate' AND core IS NULL AND jsonb_array_length(children)=2)),
 CHECK(input IS NULL OR (jsonb_typeof(input)='object' AND input->>'call_id'=id::text AND input->>'kind'=kind AND input->>'channel'=channel)),
 CHECK((status='succeeded' AND result IS NOT NULL AND jsonb_typeof(result)='object' AND result->>'complete'='true') OR(status<>'succeeded' AND result IS NULL)),
 CHECK(status NOT IN('leased','sending') OR (lease_token IS NOT NULL AND deadline_at IS NOT NULL)),
 CHECK(status NOT IN('sending','succeeded','unknown') OR send_consumed_at IS NOT NULL),
 CHECK(status IN('pending','cancelled','expired','skipped') OR (input IS NOT NULL AND input_digest ~ '^[0-9a-f]{64}$' AND protocol_digest ~ '^[0-9a-f]{64}$')),
 CHECK(send_consumed_at IS NULL OR (confirmed_at IS NOT NULL AND consent_expires_at IS NOT NULL))
);
CREATE INDEX career_diagnosis_call_owner ON career_diagnosis_calls(tenant_id,subject_id,report_id,position);
CREATE INDEX career_diagnosis_pending ON career_diagnosis_calls(status,deadline_at) WHERE status IN('queued','leased','sending');
CREATE TABLE career_diagnosis_intents (
 id UUID PRIMARY KEY,call_id UUID NOT NULL,report_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 model_digest CHAR(64) NOT NULL,input_digest CHAR(64) NOT NULL,protocol_digest CHAR(64) NOT NULL,
 created_at TIMESTAMPTZ NOT NULL,expires_at TIMESTAMPTZ NOT NULL,consumed_at TIMESTAMPTZ,request_key CHAR(64),
 FOREIGN KEY(call_id,tenant_id,subject_id) REFERENCES career_diagnosis_calls(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(report_id,tenant_id,subject_id) REFERENCES career_diagnosis_reports(id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK(expires_at>created_at AND expires_at<=created_at+interval '5 minutes'),CHECK((consumed_at IS NULL)=(request_key IS NULL)),
 UNIQUE(tenant_id,subject_id,request_key)
);
CREATE TABLE career_diagnosis_review_snapshots (
 report_id UUID NOT NULL,revision INTEGER NOT NULL CHECK(revision BETWEEN 1 AND 50),tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 decisions JSONB NOT NULL CHECK(jsonb_typeof(decisions)='array'),created_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(report_id,revision),FOREIGN KEY(report_id,tenant_id,subject_id) REFERENCES career_diagnosis_reports(id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE TABLE career_diagnosis_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL,request_key CHAR(64) NOT NULL,fingerprint TEXT NOT NULL,report_id UUID,
 PRIMARY KEY(tenant_id,subject_id,request_key),FOREIGN KEY(report_id,tenant_id,subject_id) REFERENCES career_diagnosis_reports(id,tenant_id,subject_id)
);
CREATE FUNCTION career_diagnosis_report_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE n INTEGER;leaves INTEGER;body TEXT;part JSONB;offset_rune INTEGER;channel TEXT;expected_runes INTEGER;
BEGIN
 IF TG_OP='INSERT' THEN
  IF (NEW.plan->>'protocol'='career-whole-resume-diagnosis/v1') IS DISTINCT FROM true OR (NEW.basis->>'document_id'=NEW.document_id::text) IS DISTINCT FROM true OR (NEW.basis->>'version_id'=NEW.version_id::text) IS DISTINCT FROM true OR (NEW.basis->>'extraction_run_id'=NEW.extraction_run_id::text) IS DISTINCT FROM true OR (NEW.basis->>'document_kind'='resume') IS DISTINCT FROM true OR NEW.status<>'draft' OR NEW.summary<>'' OR NEW.review_revision<>0 OR (NEW.model->>'id'=NEW.model_id) IS DISTINCT FROM true OR jsonb_typeof(NEW.plan->'cores') IS DISTINCT FROM 'array' OR jsonb_typeof(NEW.plan->'review_cores') IS DISTINCT FROM 'array' THEN RAISE EXCEPTION 'private diagnosis initial shape invalid';END IF;
  SELECT o.markdown INTO body FROM career_extraction_outputs o JOIN career_extraction_runs r ON r.id=o.run_id JOIN career_document_versions v ON v.id=r.version_id
   WHERE r.id=NEW.extraction_run_id AND r.document_id=NEW.document_id AND r.version_id=NEW.version_id AND r.tenant_id=NEW.tenant_id AND r.subject_id=NEW.subject_id AND r.status='succeeded' AND r.has_output AND r.document_kind='resume' AND v.sha256=NEW.basis->>'source_sha256' AND r.parser_version=NEW.basis->>'parser_version';
  IF (NEW.plan->>'text_sha256'=NEW.basis->>'text_sha256') IS DISTINCT FROM true OR body IS NULL OR (NEW.plan->>'text_sha256'=encode(sha256(convert_to(body,'UTF8')),'hex')) IS DISTINCT FROM true OR (NEW.plan->>'text_runes')::int IS DISTINCT FROM char_length(body) OR (NEW.plan->>'text_bytes')::int IS DISTINCT FROM octet_length(body) THEN RAISE EXCEPTION 'private diagnosis original basis invalid';END IF;
  IF NEW.structure_id IS NULL AND (jsonb_array_length(NEW.plan->'review_cores')<>0 OR (NEW.plan->>'review_runes')::int IS DISTINCT FROM 0) THEN RAISE EXCEPTION 'private diagnosis unselected review invalid';END IF;
  IF NEW.structure_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM career_structure_sets s WHERE s.id=NEW.structure_id AND s.tenant_id=NEW.tenant_id AND s.subject_id=NEW.subject_id AND s.document_id=NEW.document_id AND s.version_id=NEW.version_id AND s.extraction_run_id=NEW.extraction_run_id) THEN RAISE EXCEPTION 'private diagnosis review basis invalid';END IF;
  FOREACH channel IN ARRAY ARRAY['cores','review_cores'] LOOP
   offset_rune:=0;
   FOR part IN SELECT jsonb_array_elements(NEW.plan->channel) LOOP
    IF jsonb_typeof(part->'start') IS DISTINCT FROM 'number' OR jsonb_typeof(part->'end') IS DISTINCT FROM 'number' OR (part->>'start')::int IS DISTINCT FROM offset_rune OR (part->>'end')::int IS NULL OR (part->>'end')::int<=offset_rune THEN RAISE EXCEPTION 'private diagnosis coverage gap';END IF;
    offset_rune:=(part->>'end')::int;
   END LOOP;
   expected_runes:=CASE WHEN channel='cores' THEN char_length(body) ELSE (NEW.plan->>'review_runes')::int END;
   IF expected_runes IS NULL OR offset_rune<>expected_runes THEN RAISE EXCEPTION 'private diagnosis coverage tail missing';END IF;
  END LOOP;
  IF (NEW.plan->>'max_calls')::int IS DISTINCT FROM 2*(jsonb_array_length(NEW.plan->'cores')+jsonb_array_length(NEW.plan->'review_cores'))-1 THEN RAISE EXCEPTION 'private diagnosis call bound invalid';END IF;
  IF NEW.structure_id IS NOT NULL AND ((NEW.plan->>'review_runes')::int IS NULL OR (NEW.plan->>'review_runes')::int<=0 OR COALESCE(NEW.plan->>'review_text_sha256','')!~'^[0-9a-f]{64}$') THEN RAISE EXCEPTION 'private diagnosis selected review incomplete';END IF;
  RETURN NEW;
 END IF;
 IF TG_OP='DELETE' THEN
  UPDATE career_diagnosis_receipts SET report_id=NULL,fingerprint='' WHERE report_id=OLD.id;RETURN OLD;
 END IF;
 IF (to_jsonb(NEW)-ARRAY['status','summary','review_revision','updated_at']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['status','summary','review_revision','updated_at']) OR NEW.updated_at<OLD.updated_at THEN RAISE EXCEPTION 'private diagnosis basis immutable';END IF;
 IF OLD.status IN('complete','cancelled','expired') AND NEW.status<>OLD.status THEN RAISE EXCEPTION 'private diagnosis terminal immutable';END IF;
 IF NEW.review_revision<>OLD.review_revision AND NEW.review_revision<>OLD.review_revision+1 THEN RAISE EXCEPTION 'private diagnosis review CAS invalid';END IF;
 IF NEW.status='complete' THEN
  SELECT count(*) FILTER(WHERE kind='leaf'),count(*) INTO leaves,n FROM career_diagnosis_calls WHERE report_id=NEW.id;
  IF leaves<>jsonb_array_length(NEW.plan->'cores')+jsonb_array_length(NEW.plan->'review_cores') OR n<>2*leaves-1 OR EXISTS(SELECT 1 FROM career_diagnosis_calls WHERE report_id=NEW.id AND status<>'succeeded') THEN RAISE EXCEPTION 'private diagnosis coverage incomplete';END IF;
 END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_diagnosis_report_guard BEFORE INSERT OR UPDATE OR DELETE ON career_diagnosis_reports FOR EACH ROW EXECUTE FUNCTION career_diagnosis_report_guard();
CREATE FUNCTION career_diagnosis_call_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE parent career_diagnosis_reports;item TEXT;child career_diagnosis_calls;expected JSONB;offset_position INTEGER;
BEGIN
 IF TG_OP='DELETE' THEN
  IF EXISTS(SELECT 1 FROM career_diagnosis_reports WHERE id=OLD.report_id) THEN RAISE EXCEPTION 'private diagnosis call retained';END IF;RETURN OLD;
 END IF;
 SELECT * INTO parent FROM career_diagnosis_reports WHERE id=NEW.report_id AND tenant_id=NEW.tenant_id AND subject_id=NEW.subject_id;
 IF NOT FOUND OR NEW.model_id<>parent.model_id THEN RAISE EXCEPTION 'private diagnosis parent invalid';END IF;
 IF TG_OP='INSERT' THEN
  IF NEW.status<>'pending' OR NEW.input IS NOT NULL OR NEW.send_consumed_at IS NOT NULL THEN RAISE EXCEPTION 'private diagnosis call initial invalid';END IF;
  IF NEW.kind='leaf' THEN
   offset_position:=NEW.position;IF NEW.channel='user_review' THEN offset_position:=offset_position-jsonb_array_length(parent.plan->'cores');END IF;
   IF offset_position<0 OR (NEW.channel='original' AND offset_position>=jsonb_array_length(parent.plan->'cores')) OR (NEW.channel='user_review' AND offset_position>=jsonb_array_length(parent.plan->'review_cores')) THEN RAISE EXCEPTION 'private diagnosis leaf position invalid';END IF;
   expected:=CASE WHEN NEW.channel='original' THEN parent.plan->'cores'->offset_position ELSE parent.plan->'review_cores'->offset_position END;
   IF expected IS NULL OR NEW.core IS DISTINCT FROM expected THEN RAISE EXCEPTION 'private diagnosis leaf coverage invalid';END IF;
  ELSE
   IF NEW.children->>0=NEW.children->>1 THEN RAISE EXCEPTION 'private diagnosis duplicate child';END IF;
   FOR item IN SELECT jsonb_array_elements_text(NEW.children) LOOP
    SELECT * INTO child FROM career_diagnosis_calls WHERE id=item::uuid AND report_id=NEW.report_id AND tenant_id=NEW.tenant_id AND subject_id=NEW.subject_id;
    IF NOT FOUND OR child.status<>'succeeded' OR child.position>=NEW.position OR EXISTS(SELECT 1 FROM career_diagnosis_calls c WHERE c.report_id=NEW.report_id AND c.kind='summary' AND c.children ? item) THEN RAISE EXCEPTION 'private diagnosis summary child invalid';END IF;
   END LOOP;
  END IF;RETURN NEW;
 END IF;
 IF (to_jsonb(NEW)-ARRAY['status','safe_code','input','input_digest','protocol_digest','result','byte_size','updated_at','finished_at','confirmed_at','consent_expires_at','send_consumed_at','lease_token','deadline_at']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['status','safe_code','input','input_digest','protocol_digest','result','byte_size','updated_at','finished_at','confirmed_at','consent_expires_at','send_consumed_at','lease_token','deadline_at']) THEN RAISE EXCEPTION 'private diagnosis call identity immutable';END IF;
 IF OLD.status IN('succeeded','failed','unknown','cancelled','expired','skipped') THEN RAISE EXCEPTION 'private diagnosis call terminal immutable';END IF;
 IF OLD.input IS NOT NULL AND (NEW.input IS DISTINCT FROM OLD.input OR NEW.input_digest<>OLD.input_digest OR NEW.protocol_digest<>OLD.protocol_digest) THEN RAISE EXCEPTION 'private diagnosis disclosure immutable';END IF;
 IF OLD.send_consumed_at IS NOT NULL AND (NEW.send_consumed_at IS DISTINCT FROM OLD.send_consumed_at OR NEW.lease_token IS DISTINCT FROM OLD.lease_token OR NEW.deadline_at IS DISTINCT FROM OLD.deadline_at) THEN RAISE EXCEPTION 'private diagnosis send immutable';END IF;
 IF NEW.status<>OLD.status AND NOT ((OLD.status='pending' AND NEW.status IN('awaiting_consent','cancelled','expired')) OR (OLD.status='awaiting_consent' AND NEW.status IN('queued','cancelled','expired')) OR (OLD.status='queued' AND NEW.status IN('leased','cancelled','expired','failed')) OR (OLD.status='leased' AND NEW.status IN('sending','failed','cancelled','expired')) OR (OLD.status='sending' AND NEW.status IN('succeeded','failed','unknown','cancelled'))) THEN RAISE EXCEPTION 'private diagnosis call transition invalid';END IF;
 IF NEW.status IN('queued','leased','sending') AND (parent.status IN('complete','cancelled','expired') OR parent.expires_at<=clock_timestamp() OR NEW.consent_expires_at<=clock_timestamp()) THEN RAISE EXCEPTION 'private diagnosis consent expired';END IF;
 IF NEW.status='sending' AND NEW.send_consumed_at IS NULL OR NEW.status='succeeded' AND (parent.status IN('cancelled','expired') OR NEW.deadline_at<=clock_timestamp() OR parent.expires_at<=clock_timestamp()) THEN RAISE EXCEPTION 'private diagnosis publication fenced';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_diagnosis_call_guard BEFORE INSERT OR UPDATE OR DELETE ON career_diagnosis_calls FOR EACH ROW EXECUTE FUNCTION career_diagnosis_call_guard();
CREATE TRIGGER career_preferences_send_guard BEFORE UPDATE ON career_diagnosis_calls FOR EACH ROW EXECUTE FUNCTION career_preferences_send_guard('diagnosis','send_consumed_at');
CREATE FUNCTION career_diagnosis_intent_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE c career_diagnosis_calls;r career_diagnosis_reports;
BEGIN
 IF (to_jsonb(NEW)-ARRAY['consumed_at','request_key']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['consumed_at','request_key']) OR OLD.consumed_at IS NOT NULL OR NEW.consumed_at IS NULL OR OLD.expires_at<=clock_timestamp() THEN RAISE EXCEPTION 'private diagnosis intent immutable';END IF;
 SELECT * INTO c FROM career_diagnosis_calls WHERE id=NEW.call_id;SELECT * INTO r FROM career_diagnosis_reports WHERE id=NEW.report_id;
 IF c.report_id<>r.id OR c.status<>'awaiting_consent' OR c.input_digest<>NEW.input_digest OR c.protocol_digest<>NEW.protocol_digest OR r.model_digest<>NEW.model_digest OR r.expires_at<=clock_timestamp() THEN RAISE EXCEPTION 'private diagnosis intent binding invalid';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_diagnosis_intent_guard BEFORE UPDATE ON career_diagnosis_intents FOR EACH ROW EXECUTE FUNCTION career_diagnosis_intent_guard();
CREATE TRIGGER career_diagnosis_review_immutable BEFORE UPDATE ON career_diagnosis_review_snapshots FOR EACH ROW EXECUTE FUNCTION career_structure_snapshot_immutable();
REVOKE ALL ON TABLE career_diagnosis_reports,career_diagnosis_calls,career_diagnosis_intents,career_diagnosis_review_snapshots,career_diagnosis_receipts FROM PUBLIC;

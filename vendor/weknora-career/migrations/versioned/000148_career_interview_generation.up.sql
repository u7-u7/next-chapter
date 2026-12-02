-- No provider runtime enabled. All bindings are private owner/session scoped.
CREATE TABLE career_interview_generation_intents (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,session_id UUID NOT NULL,
 session_revision BIGINT NOT NULL CHECK(session_revision BETWEEN 1 AND 42),expected_next_sequence INTEGER NOT NULL CHECK(expected_next_sequence BETWEEN 1 AND 41 AND mod(expected_next_sequence,2)=1),
 operation TEXT NOT NULL CHECK(operation IN('question','followup','review')),
 model_id TEXT NOT NULL,model_digest CHAR(64) NOT NULL CHECK(model_digest ~ '^[0-9a-f]{64}$'),protocol_digest CHAR(64) NOT NULL CHECK(protocol_digest ~ '^[0-9a-f]{64}$'),payload_digest CHAR(64) NOT NULL CHECK(payload_digest ~ '^[0-9a-f]{64}$'),
 provider TEXT NOT NULL,model_name TEXT NOT NULL,destination TEXT NOT NULL,
 epoch BIGINT NOT NULL CHECK(epoch>=0),previous_run_id UUID,parent_run_id UUID,delivery_warning BOOLEAN NOT NULL,attempt INTEGER NOT NULL CHECK(attempt BETWEEN 1 AND 5),
 membership_id BIGINT NOT NULL,membership_updated_at TIMESTAMPTZ NOT NULL,user_updated_at TIMESTAMPTZ NOT NULL,
 created_at TIMESTAMPTZ NOT NULL,expires_at TIMESTAMPTZ NOT NULL,consumed_at TIMESTAMPTZ,request_key CHAR(64),run_id UUID,
 UNIQUE(id,session_id,tenant_id,subject_id),
 FOREIGN KEY(session_id,tenant_id,subject_id) REFERENCES career_interview_sessions(id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK(((consumed_at IS NULL AND request_key IS NULL AND run_id IS NULL) OR (consumed_at IS NOT NULL AND request_key ~ '^[0-9a-f]{64}$' AND run_id IS NOT NULL)) IS TRUE)
);
CREATE INDEX career_interview_intents_owner ON career_interview_generation_intents(tenant_id,subject_id,expires_at);
CREATE TABLE career_interview_generation_runs (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,intent_id UUID NOT NULL UNIQUE,session_id UUID NOT NULL,
 session_revision BIGINT NOT NULL CHECK(session_revision BETWEEN 1 AND 42),expected_next_sequence INTEGER NOT NULL CHECK(expected_next_sequence BETWEEN 1 AND 41 AND mod(expected_next_sequence,2)=1),operation TEXT NOT NULL CHECK(operation IN('question','followup','review')),
 status TEXT NOT NULL CHECK(status IN('queued','running','succeeded','failed','cancelled','timed_out','unknown')),error_code TEXT NOT NULL DEFAULT '',
 model_id TEXT NOT NULL,model_digest CHAR(64) NOT NULL CHECK(model_digest ~ '^[0-9a-f]{64}$'),protocol_digest CHAR(64) NOT NULL CHECK(protocol_digest ~ '^[0-9a-f]{64}$'),payload_digest CHAR(64) NOT NULL CHECK(payload_digest ~ '^[0-9a-f]{64}$'),
 epoch BIGINT NOT NULL CHECK(epoch>0),previous_run_id UUID,parent_run_id UUID,delivery_warning BOOLEAN NOT NULL,attempt INTEGER NOT NULL CHECK(attempt BETWEEN 1 AND 5),
 membership_id BIGINT NOT NULL,membership_updated_at TIMESTAMPTZ NOT NULL,user_updated_at TIMESTAMPTZ NOT NULL,
 created_at TIMESTAMPTZ NOT NULL,deadline_at TIMESTAMPTZ NOT NULL,finished_at TIMESTAMPTZ,send_consumed_at TIMESTAMPTZ,lease_token TEXT NOT NULL DEFAULT '',
 UNIQUE(id,session_id,tenant_id,subject_id),
 FOREIGN KEY(session_id,tenant_id,subject_id) REFERENCES career_interview_sessions(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(intent_id,session_id,tenant_id,subject_id) REFERENCES career_interview_generation_intents(id,session_id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(previous_run_id,session_id,tenant_id,subject_id) REFERENCES career_interview_generation_runs(id,session_id,tenant_id,subject_id),
 FOREIGN KEY(parent_run_id,session_id,tenant_id,subject_id) REFERENCES career_interview_generation_runs(id,session_id,tenant_id,subject_id),
 CHECK((status IN('queued','running') AND finished_at IS NULL) OR (status NOT IN('queued','running') AND finished_at IS NOT NULL)),
 CHECK(status<>'succeeded' OR send_consumed_at IS NOT NULL),CHECK(status<>'unknown' OR send_consumed_at IS NOT NULL)
);
CREATE UNIQUE INDEX career_interview_generation_one_live ON career_interview_generation_runs(session_id) WHERE status IN('queued','running');
CREATE UNIQUE INDEX career_interview_generation_one_success ON career_interview_generation_runs(session_id,session_revision,expected_next_sequence,operation) WHERE status='succeeded';
CREATE INDEX career_interview_generation_owner ON career_interview_generation_runs(tenant_id,subject_id,session_id,created_at DESC,id DESC);
ALTER TABLE career_interview_generation_intents ADD CONSTRAINT career_interview_intent_run FOREIGN KEY(run_id,session_id,tenant_id,subject_id) REFERENCES career_interview_generation_runs(id,session_id,tenant_id,subject_id) DEFERRABLE INITIALLY DEFERRED;
CREATE TABLE career_interview_generation_slots (
 tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,session_id UUID NOT NULL,epoch BIGINT NOT NULL CHECK(epoch>=0),head_run_id UUID,unresolved_delivery BOOLEAN NOT NULL DEFAULT false,
 PRIMARY KEY(tenant_id,subject_id,session_id),
 FOREIGN KEY(session_id,tenant_id,subject_id) REFERENCES career_interview_sessions(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(head_run_id,session_id,tenant_id,subject_id) REFERENCES career_interview_generation_runs(id,session_id,tenant_id,subject_id) DEFERRABLE INITIALLY DEFERRED,
 CHECK((epoch=0 AND head_run_id IS NULL) OR (epoch>0 AND head_run_id IS NOT NULL))
);
CREATE TABLE career_interview_generation_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL,request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),intent_id UUID,run_id UUID,session_id UUID,
 PRIMARY KEY(tenant_id,subject_id,request_key),
 FOREIGN KEY(run_id,session_id,tenant_id,subject_id) REFERENCES career_interview_generation_runs(id,session_id,tenant_id,subject_id),
 CHECK((intent_id IS NULL AND run_id IS NULL AND session_id IS NULL) OR (intent_id IS NOT NULL AND run_id IS NOT NULL AND session_id IS NOT NULL))
);
CREATE INDEX career_interview_generation_receipt_session ON career_interview_generation_receipts(session_id);
CREATE TABLE career_interview_generation_outputs (
 run_id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,session_id UUID NOT NULL,session_revision BIGINT NOT NULL,message_id UUID,question JSONB,review JSONB,created_at TIMESTAMPTZ NOT NULL,
 FOREIGN KEY(run_id,session_id,tenant_id,subject_id) REFERENCES career_interview_generation_runs(id,session_id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(message_id,session_id,tenant_id,subject_id) REFERENCES career_interview_messages(id,session_id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK(((message_id IS NOT NULL AND jsonb_typeof(question)='object' AND review IS NULL) OR (message_id IS NULL AND question IS NULL AND jsonb_typeof(review)='object')) IS TRUE)
);
CREATE UNIQUE INDEX career_interview_generation_review_once ON career_interview_generation_outputs(session_id,session_revision) WHERE review IS NOT NULL;
CREATE FUNCTION career_interview_generation_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 UPDATE career_interview_generation_receipts SET intent_id=NULL,run_id=NULL,session_id=NULL WHERE session_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;
 RETURN OLD;
END $$;
CREATE TRIGGER career_interview_generation_tombstone BEFORE DELETE ON career_interview_sessions FOR EACH ROW EXECUTE FUNCTION career_interview_generation_tombstone();
CREATE FUNCTION career_interview_generation_output_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'interview generated outputs immutable'; END $$;
CREATE TRIGGER career_interview_generation_output_guard BEFORE UPDATE ON career_interview_generation_outputs FOR EACH ROW EXECUTE FUNCTION career_interview_generation_output_guard();

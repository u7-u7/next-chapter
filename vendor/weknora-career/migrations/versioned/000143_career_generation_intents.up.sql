-- Private text is reconstructed on demand. Consent is never inferred from layout review.
CREATE TABLE career_composition_generation_intents (
 id UUID PRIMARY KEY, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 composition_id UUID NOT NULL, boundary_revision INTEGER NOT NULL CHECK(boundary_revision BETWEEN 2 AND 50),
 model_id VARCHAR(256) NOT NULL CHECK(length(model_id)>0),
 model_digest CHAR(64) NOT NULL CHECK(model_digest ~ '^[0-9a-f]{64}$'),
 payload_digest CHAR(64) NOT NULL CHECK(payload_digest ~ '^[0-9a-f]{64}$'),
 provider VARCHAR(64) NOT NULL CHECK(length(provider)>0), model_name VARCHAR(256) NOT NULL CHECK(length(model_name)>0),
 destination VARCHAR(2048) NOT NULL CHECK(length(destination)>0),
 parent_run_id UUID, prior_delivery_may_have_occurred BOOLEAN NOT NULL,
 membership_id BIGINT NOT NULL, membership_updated_at TIMESTAMPTZ NOT NULL, user_updated_at TIMESTAMPTZ NOT NULL,
 created_at TIMESTAMPTZ NOT NULL, expires_at TIMESTAMPTZ NOT NULL CHECK(expires_at>created_at AND expires_at<=created_at+INTERVAL '5 minutes'),
 consumed_at TIMESTAMPTZ, request_key CHAR(64), run_id UUID,
 CHECK((consumed_at IS NULL AND request_key IS NULL AND run_id IS NULL) OR
       (consumed_at IS NOT NULL AND request_key IS NOT NULL AND request_key ~ '^[0-9a-f]{64}$' AND run_id IS NOT NULL)),
 UNIQUE(tenant_id,subject_id,request_key),
 FOREIGN KEY(composition_id,boundary_revision,tenant_id,subject_id)
 REFERENCES career_composition_snapshots(composition_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(run_id,tenant_id,subject_id) REFERENCES career_composition_generations(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(parent_run_id,tenant_id,subject_id) REFERENCES career_composition_generations(id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE INDEX career_generation_intent_owner ON career_composition_generation_intents(tenant_id,subject_id,created_at);
CREATE FUNCTION career_generation_intent_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (to_jsonb(NEW)-ARRAY['consumed_at','request_key','run_id']) IS DISTINCT FROM
    (to_jsonb(OLD)-ARRAY['consumed_at','request_key','run_id']) THEN RAISE EXCEPTION 'generation intent binding is immutable'; END IF;
 IF OLD.consumed_at IS NOT NULL AND NEW IS DISTINCT FROM OLD THEN RAISE EXCEPTION 'generation intent already consumed'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_generation_intent_guard_before_update BEFORE UPDATE ON career_composition_generation_intents FOR EACH ROW EXECUTE FUNCTION career_generation_intent_guard();

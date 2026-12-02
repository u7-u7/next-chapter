-- Nonrolling: old workers cannot reconstruct the opt-in v2 rewrite protocol.
LOCK TABLE career_composition_generation_intents,career_composition_generations IN ACCESS EXCLUSIVE MODE;
ALTER TABLE career_composition_generation_intents ADD COLUMN include_rewrite_reason BOOLEAN NOT NULL DEFAULT FALSE,
 ADD CONSTRAINT career_intent_reason_operation CHECK(NOT include_rewrite_reason OR operation='rewrite');
ALTER TABLE career_composition_generations ADD COLUMN include_rewrite_reason BOOLEAN NOT NULL DEFAULT FALSE,
 ADD CONSTRAINT career_generation_reason_operation CHECK(NOT include_rewrite_reason OR operation='rewrite');

-- Existing 142/143 to_jsonb UPDATE guards already make this new disclosure
-- field immutable; do not create another mutable-field allowlist here.
-- Keep the existing complete consent/run guard and additionally bind the new
-- mode. A valid old protocol digest cannot authorize a reason-enabled run.
CREATE FUNCTION career_rewrite_reason_consumption_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN;
BEGIN
 IF NEW.operation<>'rewrite' OR NEW.consumed_at IS NULL THEN RETURN NEW;END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_composition_generations WHERE id=$1 AND tenant_id=$2 AND subject_id=$3 AND include_rewrite_reason=$4)',TG_TABLE_SCHEMA)
 INTO valid USING NEW.run_id,NEW.tenant_id,NEW.subject_id,NEW.include_rewrite_reason;
 IF NOT valid THEN RAISE EXCEPTION 'rewrite reason consent/run binding invalid';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_rewrite_reason_consumption_guard BEFORE UPDATE ON career_composition_generation_intents
 FOR EACH ROW EXECUTE FUNCTION career_rewrite_reason_consumption_guard();
REVOKE ALL ON FUNCTION career_rewrite_reason_consumption_guard() FROM PUBLIC;

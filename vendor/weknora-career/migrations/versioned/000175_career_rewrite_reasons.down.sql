LOCK TABLE career_composition_generation_intents,career_composition_generations IN ACCESS EXCLUSIVE MODE NOWAIT;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_composition_generation_intents WHERE include_rewrite_reason)
 OR EXISTS(SELECT 1 FROM career_composition_generations WHERE include_rewrite_reason) THEN
  RAISE EXCEPTION 'reason-enabled rewrite consent or run history retained';
 END IF;
END $$;
DROP TRIGGER career_rewrite_reason_consumption_guard ON career_composition_generation_intents;
DROP FUNCTION career_rewrite_reason_consumption_guard();
ALTER TABLE career_composition_generation_intents DROP CONSTRAINT career_intent_reason_operation, DROP COLUMN include_rewrite_reason;
ALTER TABLE career_composition_generations DROP CONSTRAINT career_generation_reason_operation, DROP COLUMN include_rewrite_reason;

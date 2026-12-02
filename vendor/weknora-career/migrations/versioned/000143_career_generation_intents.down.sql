DO $$ BEGIN
 LOCK TABLE career_composition_generation_intents IN ACCESS EXCLUSIVE MODE;
 IF EXISTS(SELECT 1 FROM career_composition_generation_intents) THEN
  RAISE EXCEPTION 'cannot remove intent schema with consent history';
 END IF;
 DROP TABLE career_composition_generation_intents;
 DROP FUNCTION career_generation_intent_guard();
END $$;

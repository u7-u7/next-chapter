DO $$ BEGIN
 LOCK TABLE career_composition_generation_slots,career_composition_generations,career_composition_generation_intents IN ACCESS EXCLUSIVE MODE;
 IF EXISTS(SELECT 1 FROM career_composition_generations)
 OR EXISTS(SELECT 1 FROM career_composition_generation_intents)
 OR EXISTS(SELECT 1 FROM career_composition_generation_slots WHERE epoch>0 OR legacy_blocked) THEN
  RAISE EXCEPTION 'cannot remove generation slot protection with history';
 END IF;
 ALTER TABLE career_composition_generation_intents DROP COLUMN expected_slot_epoch;
 ALTER TABLE career_composition_generation_intents DROP COLUMN expected_head_run_id;
 DROP TABLE career_composition_generation_slots;
 ALTER TABLE career_composition_generations DROP CONSTRAINT career_generation_slot_head_owner;
END $$;

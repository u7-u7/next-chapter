-- Do not erase consent/delivery evidence or proposals during rollback.
DO $$ BEGIN
 LOCK TABLE career_composition_generations, career_composition_generation_receipts, career_composition_proposals IN ACCESS EXCLUSIVE MODE;
 IF EXISTS(SELECT 1 FROM career_composition_generations)
    OR EXISTS(SELECT 1 FROM career_composition_generation_receipts) THEN
  RAISE EXCEPTION 'cannot remove generation schema with history';
 END IF;
DROP TABLE career_composition_generation_receipts;
DROP TABLE career_composition_proposals;
DROP FUNCTION career_generation_proposal_guard();
DROP TABLE career_composition_generations;
DROP FUNCTION career_generation_guard();
DROP FUNCTION career_generation_tombstone();
ALTER TABLE career_composition_snapshots DROP CONSTRAINT career_composition_snapshot_owner_revision;
END $$;

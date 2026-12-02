-- Fail safely when reviewed history exists; never discard user decisions.
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_composition_snapshots WHERE stage<>'baseline') THEN
  RAISE EXCEPTION 'cannot remove boundary schema with reviewed history';
 END IF;
END $$;
DROP TRIGGER career_composition_boundary_binding_before_insert ON career_composition_snapshots;
DROP FUNCTION career_composition_boundary_binding();
ALTER TABLE career_composition_snapshots DROP CONSTRAINT career_composition_snapshot_boundary_stage;
ALTER TABLE career_composition_snapshots DROP COLUMN boundary_review;
ALTER TABLE career_composition_snapshots ADD CONSTRAINT career_composition_snapshots_stage_check CHECK(stage='baseline');

-- Layout review is not generation, fact verification or provider consent.
ALTER TABLE career_composition_snapshots ADD COLUMN boundary_review JSONB;
ALTER TABLE career_composition_snapshots DROP CONSTRAINT career_composition_snapshots_stage_check;
ALTER TABLE career_composition_snapshots ADD CONSTRAINT career_composition_snapshot_boundary_stage CHECK (
 (stage='baseline' AND boundary_review IS NULL) OR
 (stage='boundary_reviewed' AND boundary_review IS NOT NULL AND
  (jsonb_typeof(boundary_review)='object' AND
   jsonb_typeof(boundary_review->'blocks')='array' AND
   jsonb_array_length(boundary_review->'blocks') BETWEEN 1 AND 200) IS TRUE)
);
CREATE FUNCTION career_composition_boundary_binding() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE b JSONB;
BEGIN
 IF NEW.stage='boundary_reviewed' THEN
  SELECT basis INTO b FROM career_compositions
   WHERE id=NEW.composition_id AND tenant_id=NEW.tenant_id AND subject_id=NEW.subject_id;
  IF (NEW.boundary_review->>'resume_id'=b#>>'{resume,structure_id}' AND
      NEW.boundary_review->'resume_revision'=b#>'{resume,revision}' AND
      NEW.boundary_review->'resume_basis'=b#>'{resume,source}' AND
      NEW.boundary_review->>'job_id'=b#>>'{job,structure_id}' AND
      NEW.boundary_review->'job_revision'=b#>'{job,revision}' AND
      NEW.boundary_review->'job_basis'=b#>'{job,source}') IS NOT TRUE THEN
   RAISE EXCEPTION 'private composition boundary source mismatch';
  END IF;
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER career_composition_boundary_binding_before_insert
 BEFORE INSERT ON career_composition_snapshots FOR EACH ROW EXECUTE FUNCTION career_composition_boundary_binding();

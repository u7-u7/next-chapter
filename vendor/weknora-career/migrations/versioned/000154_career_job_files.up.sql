-- Non-rolling migration: stop/drain old API/workers. Caller runs this whole file
-- transactionally. Fixed lock order is shared with DOWN, before every preflight.
LOCK TABLE career_documents,career_document_versions,career_extraction_runs,career_structure_sets,career_native_source_bindings IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_extraction_runs r LEFT JOIN career_documents d ON d.id=r.document_id AND d.tenant_id=r.tenant_id AND d.subject_id=r.subject_id WHERE d.id IS NULL OR d.kind<>'resume') THEN
 RAISE EXCEPTION 'legacy extraction kind cannot be proved';END IF;
END $$;
ALTER TABLE career_extraction_runs ADD COLUMN document_kind VARCHAR(10);
UPDATE career_extraction_runs r SET document_kind=d.kind FROM career_documents d WHERE d.id=r.document_id AND d.tenant_id=r.tenant_id AND d.subject_id=r.subject_id;
ALTER TABLE career_extraction_runs ALTER COLUMN document_kind SET NOT NULL;
ALTER TABLE career_extraction_runs ADD CONSTRAINT career_extraction_document_kind CHECK(document_kind IN('resume','job'));
ALTER TABLE career_documents ADD CONSTRAINT career_document_exact_kind UNIQUE(id,tenant_id,subject_id,kind);
ALTER TABLE career_extraction_runs ADD CONSTRAINT career_extraction_source_kind FOREIGN KEY(document_id,tenant_id,subject_id,document_kind) REFERENCES career_documents(id,tenant_id,subject_id,kind) ON DELETE CASCADE;
-- Match only the inspected provenance conjunction, never remove unrelated checks.
DO $$ DECLARE target REGCLASS; found_name TEXT; n INTEGER; BEGIN
 FOREACH target IN ARRAY ARRAY['career_structure_sets'::regclass,'career_native_source_bindings'::regclass] LOOP
  SELECT count(*),min(conname::text) INTO n,found_name FROM pg_constraint WHERE conrelid=target AND contype='c' AND pg_get_constraintdef(oid) LIKE '%source_provenance%' AND pg_get_constraintdef(oid) LIKE '%extracted_resume%' AND pg_get_constraintdef(oid) LIKE '%provided_job_text%' AND pg_get_constraintdef(oid) LIKE '%extraction_run_id%' AND pg_get_constraintdef(oid) LIKE '%parser_version%';
  IF n<>1 THEN RAISE EXCEPTION 'legacy provenance constraint not uniquely identified';END IF;
  EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I',target,found_name);
 END LOOP;
END $$;
ALTER TABLE career_structure_sets ADD CONSTRAINT career_structure_provenance_kind CHECK(
 (document_kind='resume' AND source_provenance='extracted_resume' AND extraction_run_id IS NOT NULL AND parser_version IS NOT NULL) OR
 (document_kind='job' AND source_provenance='provided_job_text' AND extraction_run_id IS NULL AND parser_version IS NULL) OR
 (document_kind='job' AND source_provenance='extracted_job' AND extraction_run_id IS NOT NULL AND parser_version IS NOT NULL));
ALTER TABLE career_native_source_bindings ADD CONSTRAINT career_native_provenance_kind CHECK(
 (document_kind='resume' AND source_provenance='extracted_resume' AND extraction_run_id IS NOT NULL AND parser_version IS NOT NULL) OR
 (document_kind='job' AND source_provenance='provided_job_text' AND extraction_run_id IS NULL AND parser_version IS NULL) OR
 (document_kind='job' AND source_provenance='extracted_job' AND extraction_run_id IS NOT NULL AND parser_version IS NOT NULL));
CREATE FUNCTION career_extraction_identity_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (to_jsonb(NEW)-ARRAY['status','started_at','finished_at','deadline_at','error_code','has_output','events','lease_token','next_dispatch_at','enqueue_attempts']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['status','started_at','finished_at','deadline_at','error_code','has_output','events','lease_token','next_dispatch_at','enqueue_attempts']) THEN RAISE EXCEPTION 'private extraction identity immutable';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_extraction_identity_guard BEFORE UPDATE ON career_extraction_runs FOR EACH ROW EXECUTE FUNCTION career_extraction_identity_guard();

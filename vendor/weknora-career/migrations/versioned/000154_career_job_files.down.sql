-- Stop/drain matching API/workers. Same transaction and fixed lock order as UP.
LOCK TABLE career_documents,career_document_versions,career_extraction_runs,career_structure_sets,career_native_source_bindings IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_document_versions v JOIN career_documents d ON d.id=v.document_id AND d.tenant_id=v.tenant_id AND d.subject_id=v.subject_id WHERE d.kind='job' AND v.source_kind='file') OR
 EXISTS(SELECT 1 FROM career_extraction_runs WHERE document_kind='job') OR
 EXISTS(SELECT 1 FROM career_structure_sets WHERE source_provenance='extracted_job') OR
 EXISTS(SELECT 1 FROM career_native_source_bindings WHERE source_provenance='extracted_job') THEN RAISE EXCEPTION 'file job data requires current schema';END IF;
 -- All downstream owned source/version/run FKs remain in force. Any live file-JD
 -- descendant therefore keeps at least one checked source above alive. Opaque
 -- deletion receipts contain no such source and are intentionally preserved.
END $$;
ALTER TABLE career_structure_sets DROP CONSTRAINT career_structure_provenance_kind;
ALTER TABLE career_structure_sets ADD CONSTRAINT career_structure_sets_check CHECK(
 (document_kind='resume' AND source_provenance='extracted_resume' AND extraction_run_id IS NOT NULL AND parser_version IS NOT NULL) OR
 (document_kind='job' AND source_provenance='provided_job_text' AND extraction_run_id IS NULL AND parser_version IS NULL));
ALTER TABLE career_native_source_bindings DROP CONSTRAINT career_native_provenance_kind;
ALTER TABLE career_native_source_bindings ADD CONSTRAINT career_native_source_bindings_check CHECK(
 (document_kind='resume' AND source_provenance='extracted_resume' AND extraction_run_id IS NOT NULL AND parser_version IS NOT NULL) OR
 (document_kind='job' AND source_provenance='provided_job_text' AND extraction_run_id IS NULL AND parser_version IS NULL));
DROP TRIGGER career_extraction_identity_guard ON career_extraction_runs;
DROP FUNCTION career_extraction_identity_guard();
ALTER TABLE career_extraction_runs DROP CONSTRAINT career_extraction_source_kind;
ALTER TABLE career_documents DROP CONSTRAINT career_document_exact_kind;
ALTER TABLE career_extraction_runs DROP CONSTRAINT career_extraction_document_kind;
ALTER TABLE career_extraction_runs DROP COLUMN document_kind;

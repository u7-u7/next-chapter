-- Nonrolling catalog-only extension. No retrieval/model/external-send authority.
LOCK TABLE career_evaluation_evidence,career_evaluation_snapshots,career_memories,career_memory_snapshots IN ACCESS EXCLUSIVE MODE;
ALTER TABLE career_evaluation_evidence
 ALTER COLUMN document_id DROP NOT NULL, ALTER COLUMN version_id DROP NOT NULL,
 ADD COLUMN memory_id UUID, ADD COLUMN memory_revision BIGINT, ADD COLUMN memory_basis JSONB,
 ADD CONSTRAINT career_evaluation_memory_owner_fk FOREIGN KEY(memory_id,memory_revision,tenant_id,subject_id)
 REFERENCES career_memory_snapshots(memory_id,revision,tenant_id,subject_id) ON DELETE CASCADE;
CREATE INDEX career_evaluation_memory_dependency ON career_evaluation_evidence(tenant_id,subject_id,memory_id) WHERE memory_id IS NOT NULL;
ALTER TABLE career_evaluation_evidence ADD CONSTRAINT career_evaluation_source_family CHECK((
 (COALESCE(input->>'source_kind','') IN('','document') AND NOT(input ? 'memory_ref') AND memory_id IS NULL AND memory_revision IS NULL AND memory_basis IS NULL AND document_id IS NOT NULL AND version_id IS NOT NULL)
 OR
 (input->>'source_kind'='memory' AND memory_id IS NOT NULL AND memory_revision BETWEEN 2 AND 100 AND memory_basis IS NOT NULL AND document_id IS NULL AND version_id IS NULL AND extraction_run_id IS NULL AND parser_version IS NULL
 AND input=jsonb_build_object('id',evidence_id,'source_kind','memory','memory_ref',jsonb_build_object('memory_id',memory_id,'revision',memory_revision))
 AND memory_basis=jsonb_build_object('memory_id',memory_id,'revision',memory_revision,'content_sha256',memory_basis->>'content_sha256') AND (memory_basis->>'content_sha256') ~ '^[0-9a-f]{64}$'
 AND basis='{"document_id":"","version_id":"","document_kind":"","source_sha256":"","text_sha256":"","source_provenance":"","extraction_run_id":null,"parser_version":null,"schema_version":"","ruleset_version":""}'::jsonb)
) IS TRUE);
CREATE FUNCTION career_evaluation_memory_insert_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.memory_id IS NOT NULL AND NOT EXISTS(
 SELECT 1 FROM career_memories m JOIN career_memory_snapshots s ON s.memory_id=m.id AND s.revision=NEW.memory_revision AND s.tenant_id=m.tenant_id AND s.subject_id=m.subject_id
 WHERE m.id=NEW.memory_id AND m.tenant_id=NEW.tenant_id AND m.subject_id=NEW.subject_id AND m.current_revision=NEW.memory_revision
 AND s.content->>'status'='confirmed' AND s.content->'confirmed_revision'=to_jsonb(NEW.memory_revision)
 AND NEW.memory_basis->>'content_sha256'=encode(sha256(convert_to(s.content->>'content','UTF8')),'hex'))
 THEN RAISE EXCEPTION 'private evaluation memory source invalid'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_evaluation_memory_insert_guard BEFORE INSERT ON career_evaluation_evidence FOR EACH ROW EXECUTE FUNCTION career_evaluation_memory_insert_guard();
CREATE OR REPLACE VIEW career_memory_context_edges AS
SELECT r.tenant_id,r.subject_id,'match'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_match_reports r JOIN career_structure_sets s ON s.id=r.resume_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'match'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_match_reports r JOIN career_structure_sets s ON s.id=r.job_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'interview'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_interview_sessions r JOIN career_structure_sets s ON s.id=r.resume_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'interview'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_interview_sessions r JOIN career_structure_sets s ON s.id=r.job_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'roadmap'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_roadmaps r JOIN career_structure_sets s ON s.id=r.resume_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'roadmap'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_roadmaps r JOIN career_structure_sets s ON s.id=r.job_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'composition'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_compositions r JOIN career_structure_sets s ON s.id=r.resume_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'composition'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_compositions r JOIN career_structure_sets s ON s.id=r.job_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT tenant_id,subject_id,'roadmap',roadmap_id,'match',report_id,false FROM career_roadmap_source_links WHERE report_id IS NOT NULL
UNION
SELECT tenant_id,subject_id,'roadmap',roadmap_id,'interview',session_id,false FROM career_roadmap_source_links WHERE session_id IS NOT NULL
UNION
SELECT tenant_id,subject_id,'memory',memory_id,'match',report_id,false FROM career_memory_source_links WHERE report_id IS NOT NULL
UNION
SELECT tenant_id,subject_id,'memory',memory_id,'interview',session_id,false FROM career_memory_source_links WHERE session_id IS NOT NULL
UNION
SELECT tenant_id,subject_id,'memory',memory_id,'roadmap',roadmap_id,false FROM career_memory_source_links WHERE roadmap_id IS NOT NULL
UNION
SELECT tenant_id,subject_id,'interview',session_id,'memory',memory_id,true FROM career_interview_session_memory_links
UNION
SELECT e.tenant_id,e.subject_id,'evaluation',e.dataset_id,d.kind::text,e.document_id,false FROM career_evaluation_evidence e JOIN career_documents d ON d.id=e.document_id AND d.tenant_id=e.tenant_id AND d.subject_id=e.subject_id
UNION
SELECT e.tenant_id,e.subject_id,'evaluation',e.dataset_id,'memory',e.memory_id,false FROM career_evaluation_evidence e JOIN career_memories m ON m.id=e.memory_id AND m.tenant_id=e.tenant_id AND m.subject_id=e.subject_id WHERE e.memory_id IS NOT NULL;

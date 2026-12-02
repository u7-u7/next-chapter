-- No cleanup to manufacture downgrade eligibility: historical memory facts block it.
LOCK TABLE career_evaluation_evidence,career_evaluation_snapshots IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_evaluation_evidence WHERE memory_id IS NOT NULL OR memory_revision IS NOT NULL OR memory_basis IS NOT NULL OR input ? 'source_kind' OR input ? 'memory_ref')
 OR EXISTS(SELECT 1 FROM career_evaluation_snapshots s CROSS JOIN LATERAL jsonb_array_elements(s.content->'evidence') e WHERE e ? 'source_kind' OR e ? 'memory_ref' OR e ? 'memory_basis')
 THEN RAISE EXCEPTION 'memory evaluation history blocks rollback'; END IF;
END $$;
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
SELECT e.tenant_id,e.subject_id,'evaluation',e.dataset_id,d.kind::text,e.document_id,false FROM career_evaluation_evidence e JOIN career_documents d ON d.id=e.document_id AND d.tenant_id=e.tenant_id AND d.subject_id=e.subject_id;
DROP TRIGGER career_evaluation_memory_insert_guard ON career_evaluation_evidence;
DROP FUNCTION career_evaluation_memory_insert_guard();
DROP INDEX career_evaluation_memory_dependency;
ALTER TABLE career_evaluation_evidence DROP CONSTRAINT career_evaluation_source_family,DROP CONSTRAINT career_evaluation_memory_owner_fk,
 DROP COLUMN memory_basis,DROP COLUMN memory_revision,DROP COLUMN memory_id,ALTER COLUMN document_id SET NOT NULL,ALTER COLUMN version_id SET NOT NULL;

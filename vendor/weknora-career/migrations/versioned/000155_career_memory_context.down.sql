-- Nonrolling rollback; no cleanup to manufacture downgrade eligibility.
LOCK TABLE career_documents,career_match_reports,career_roadmaps,career_memories,career_interview_sessions,career_interview_generation_intents,career_interview_generation_runs,career_interview_intent_disclosures,career_interview_intent_memory_links,career_interview_run_memory_links,career_interview_session_memory_links,career_deletion_previews,career_deletion_receipts IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_interview_generation_intents WHERE context_erased_at IS NOT NULL OR context_protocol<>'') OR EXISTS(SELECT 1 FROM career_interview_generation_runs WHERE context_erased_at IS NOT NULL OR context_protocol<>'') OR EXISTS(SELECT 1 FROM career_interview_intent_disclosures) OR EXISTS(SELECT 1 FROM career_interview_intent_memory_links) OR EXISTS(SELECT 1 FROM career_interview_run_memory_links) OR EXISTS(SELECT 1 FROM career_interview_session_memory_links) OR EXISTS(SELECT 1 FROM career_deletion_previews) OR EXISTS(SELECT 1 FROM career_deletion_receipts) THEN RAISE EXCEPTION '155 context history blocks rollback'; END IF; END $$;
DROP VIEW career_memory_context_edges;
DROP TRIGGER career_memory_context_delete ON career_memories; DROP FUNCTION career_memory_context_delete();
DROP TABLE career_deletion_receipts,career_deletion_previews,career_interview_session_memory_links,career_interview_run_memory_links,career_interview_intent_memory_links,career_interview_intent_disclosures;
DROP FUNCTION career_memory_context_immutable();
DROP TRIGGER career_interview_intent_erased_guard ON career_interview_generation_intents; ALTER TABLE career_interview_generation_intents DROP CONSTRAINT career_interview_intents_context_shape, DROP COLUMN context_erased_at, DROP COLUMN context_protocol;
DROP TRIGGER career_interview_run_erased_guard ON career_interview_generation_runs; ALTER TABLE career_interview_generation_runs DROP CONSTRAINT career_interview_runs_context_shape, DROP COLUMN context_erased_at, DROP COLUMN context_protocol;
DROP FUNCTION career_interview_erased_irreversible();

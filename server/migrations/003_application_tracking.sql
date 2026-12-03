-- Enrich the existing owner-scoped records without replacing rows or changing their revisions.
ALTER TABLE job_assistant.applications
  ADD COLUMN IF NOT EXISTS tracking JSONB NOT NULL DEFAULT '{}'::jsonb;

CREATE INDEX IF NOT EXISTS opportunity_bookmarks_application_owner_idx
  ON job_assistant.opportunity_bookmarks(owner, application_id)
  WHERE application_id IS NOT NULL;

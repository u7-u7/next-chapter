-- Adds only the public catalog and its per-user join receipts to the existing app schema.
-- No new database, RAG table, original document, credential or existing application is changed.
CREATE TABLE IF NOT EXISTS job_assistant.opportunity_sources (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, homepage TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('official','open-data')), license TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'idle' CHECK (status IN ('idle','syncing','ready','partial','failed')),
  generation INTEGER NOT NULL DEFAULT 0, snapshot_at TIMESTAMPTZ,
  last_attempt_at TIMESTAMPTZ, last_success_at TIMESTAMPTZ, last_error TEXT,
  sync_token UUID, lease_until TIMESTAMPTZ, updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS job_assistant.opportunities (
  id UUID PRIMARY KEY, source_id TEXT NOT NULL REFERENCES job_assistant.opportunity_sources(id), external_id TEXT NOT NULL,
  title TEXT NOT NULL, company TEXT NOT NULL, locations TEXT[] NOT NULL DEFAULT '{}', country TEXT NOT NULL DEFAULT '',
  category TEXT NOT NULL DEFAULT '其他', recruitment_type TEXT NOT NULL DEFAULT 'unknown' CHECK (recruitment_type IN ('social','campus','internship','unknown')),
  employment_type TEXT NOT NULL DEFAULT '', salary TEXT NOT NULL DEFAULT '', experience TEXT NOT NULL DEFAULT '', education TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '', requirements TEXT NOT NULL DEFAULT '', source_url TEXT NOT NULL, source_link_kind TEXT NOT NULL DEFAULT 'detail' CHECK (source_link_kind IN ('detail','board')),
  availability TEXT NOT NULL DEFAULT 'active' CHECK (availability IN ('active','unknown','missing','closed')),
  revision INTEGER NOT NULL DEFAULT 1, content_hash TEXT NOT NULL,
  posted_at TIMESTAMPTZ, source_updated_at TIMESTAMPTZ, fetched_at TIMESTAMPTZ, snapshot_at TIMESTAMPTZ,
  first_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(), last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  seen_generation INTEGER NOT NULL DEFAULT 0, missing_count INTEGER NOT NULL DEFAULT 0,
  UNIQUE(source_id, external_id)
);
CREATE TABLE IF NOT EXISTS job_assistant.opportunity_bookmarks (
  owner TEXT NOT NULL, opportunity_id UUID NOT NULL REFERENCES job_assistant.opportunities(id),
  state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','ready','failed')),
  document_id UUID, application_id UUID REFERENCES job_assistant.applications(id) ON DELETE SET NULL,
  imported_revision INTEGER NOT NULL, imported_snapshot JSONB NOT NULL, operation_key UUID NOT NULL, claim_token UUID, lease_until TIMESTAMPTZ,
  last_error TEXT, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY(owner, opportunity_id)
);
CREATE INDEX IF NOT EXISTS opportunities_source_state_idx ON job_assistant.opportunities(source_id, availability, updated_at DESC);
CREATE INDEX IF NOT EXISTS opportunities_type_state_idx ON job_assistant.opportunities(recruitment_type, availability);
CREATE INDEX IF NOT EXISTS opportunities_locations_idx ON job_assistant.opportunities USING GIN(locations);
CREATE INDEX IF NOT EXISTS opportunity_bookmarks_document_idx ON job_assistant.opportunity_bookmarks(owner, document_id);

-- Lightweight follows stay separate from joining a job and creating a private copy.
CREATE TABLE IF NOT EXISTS job_assistant.opportunity_favorites (
  owner TEXT NOT NULL, opportunity_id UUID NOT NULL REFERENCES job_assistant.opportunities(id) ON DELETE CASCADE,
  seen_revision INTEGER NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY(owner, opportunity_id)
);
CREATE TABLE IF NOT EXISTS job_assistant.opportunity_searches (
  owner TEXT NOT NULL, id UUID NOT NULL, criteria JSONB NOT NULL,
  subscribed BOOLEAN NOT NULL DEFAULT TRUE, seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY(owner,id)
);
CREATE INDEX IF NOT EXISTS opportunities_china_changes_idx
  ON job_assistant.opportunities(updated_at) WHERE china_eligible;

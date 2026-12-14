-- Calendar clients authenticate independently from browser sessions.
CREATE TABLE IF NOT EXISTS job_assistant.calendar_subscriptions (
  owner TEXT PRIMARY KEY,
  token_hash TEXT UNIQUE NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

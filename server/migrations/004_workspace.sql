CREATE TABLE IF NOT EXISTS job_assistant.archived_documents (
  owner text NOT NULL, document_id uuid NOT NULL, kind text NOT NULL CHECK (kind IN ('job','resume')),
  archived_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(owner, document_id)
);
CREATE TABLE IF NOT EXISTS job_assistant.experiences (
  owner text NOT NULL, id uuid NOT NULL, content jsonb NOT NULL,
  revision integer NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY(owner,id)
);

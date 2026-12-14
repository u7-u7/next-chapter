-- The inbox is derived from live records. Only opaque event keys and preferences persist.
CREATE TABLE IF NOT EXISTS job_assistant.notice_preferences (
  owner text PRIMARY KEY,
  settings jsonb,
  read_ids text[] NOT NULL DEFAULT '{}'
);

CREATE TABLE IF NOT EXISTS job_assistant.notice_devices (
  id text PRIMARY KEY,
  owner text NOT NULL,
  subscription text NOT NULL,
  installation text NOT NULL,
  added_at timestamptz NOT NULL DEFAULT now(),
  next_check timestamptz NOT NULL DEFAULT now(),
  claim uuid,
  sent_ids text[] NOT NULL DEFAULT '{}',
  failures integer NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS notice_devices_owner ON job_assistant.notice_devices(owner);
CREATE INDEX IF NOT EXISTS notice_devices_due ON job_assistant.notice_devices(installation,next_check);

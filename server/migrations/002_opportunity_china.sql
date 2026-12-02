-- Read-side projection only. Preserve original source country/locations and all personal records.
ALTER TABLE job_assistant.opportunities ADD COLUMN IF NOT EXISTS china_eligible BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE job_assistant.opportunities ADD COLUMN IF NOT EXISTS china_locations TEXT[] NOT NULL DEFAULT '{}';
CREATE INDEX IF NOT EXISTS opportunities_china_recent_idx ON job_assistant.opportunities
  (date_trunc('week', greatest(posted_at,source_updated_at) AT TIME ZONE 'Asia/Shanghai') DESC NULLS LAST, id) WHERE china_eligible;
CREATE INDEX IF NOT EXISTS opportunities_china_locations_idx ON job_assistant.opportunities USING GIN(china_locations) WHERE china_eligible;

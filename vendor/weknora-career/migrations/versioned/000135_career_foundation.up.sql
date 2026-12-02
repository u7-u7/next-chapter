-- D1 personal Career foundations. No workflow/module readiness is implied.
-- No FK to users: subject_id is the authenticated principal StorageID(), not a raw user UUID.
CREATE TABLE career_profiles (
    id UUID PRIMARY KEY,
    tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    subject_id VARCHAR(512) NOT NULL CHECK (left(subject_id, 9) = 'web_user:' AND length(subject_id) > 9),
    display_name VARCHAR(80) NOT NULL DEFAULT '',
    education_level VARCHAR(40) NOT NULL DEFAULT '',
    graduation_year INTEGER CHECK (graduation_year BETWEEN 1950 AND 2100),
    city VARCHAR(80) NOT NULL DEFAULT '',
    experience_summary TEXT NOT NULL DEFAULT '' CHECK (char_length(experience_summary) <= 4000),
    skills JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(skills) = 'array' AND jsonb_array_length(skills) <= 50),
    preferred_locations JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(preferred_locations) = 'array' AND jsonb_array_length(preferred_locations) <= 20),
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT career_profiles_owner UNIQUE (tenant_id, subject_id)
);
CREATE TABLE career_goals (
    id UUID PRIMARY KEY,
    tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    subject_id VARCHAR(512) NOT NULL CHECK (left(subject_id, 9) = 'web_user:' AND length(subject_id) > 9),
    title VARCHAR(120) NOT NULL CHECK (char_length(btrim(title)) > 0),
    target_role VARCHAR(120) NOT NULL CHECK (char_length(btrim(target_role)) > 0),
    target_date VARCHAR(10) CHECK (target_date ~ '^\d{4}-\d{2}-\d{2}$' AND to_char(target_date::date, 'YYYY-MM-DD') = target_date),
    priority VARCHAR(10) NOT NULL CHECK (priority IN ('high', 'medium', 'low')),
    status VARCHAR(10) NOT NULL CHECK (status IN ('active', 'paused', 'completed')),
    notes TEXT NOT NULL DEFAULT '' CHECK (char_length(notes) <= 4000),
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX career_goals_owner ON career_goals (tenant_id, subject_id, created_at DESC, id DESC);

CREATE TABLE career_roadmap_generations (
 id UUID PRIMARY KEY, tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL, roadmap_id UUID NOT NULL, base_revision BIGINT NOT NULL CHECK(base_revision>0),
 model_id TEXT NOT NULL, model_digest TEXT NOT NULL, provider TEXT NOT NULL, model_name TEXT NOT NULL, destination TEXT NOT NULL,
 payload_digest TEXT NOT NULL, protocol_digest TEXT NOT NULL,
 input JSONB NOT NULL CHECK(octet_length(input::text)<=1048576), messages JSONB NOT NULL CHECK(octet_length(messages::text)<=2097152), proposal JSONB,
 membership_id BIGINT NOT NULL,membership_updated_at TIMESTAMPTZ NOT NULL,user_updated_at TIMESTAMPTZ NOT NULL,
 status TEXT NOT NULL CHECK(status IN('awaiting_consent','running','succeeded','failed','cancelled','unknown')),
 safe_code TEXT NOT NULL DEFAULT '',delivery_warning BOOLEAN NOT NULL DEFAULT FALSE,delivery_unknown BOOLEAN NOT NULL DEFAULT FALSE,
 expires_at TIMESTAMPTZ NOT NULL,consumed_at TIMESTAMPTZ,deadline_at TIMESTAMPTZ,created_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL,
 UNIQUE(id,tenant_id,subject_id),
 FOREIGN KEY(roadmap_id,tenant_id,subject_id) REFERENCES career_roadmaps(id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK((consumed_at IS NULL AND deadline_at IS NULL AND status IN('awaiting_consent','cancelled','failed')) OR (consumed_at IS NOT NULL AND deadline_at IS NOT NULL AND status<>'awaiting_consent')),
 CHECK((status='succeeded')=(proposal IS NOT NULL))
);
CREATE INDEX career_roadmap_generation_owner ON career_roadmap_generations(tenant_id,subject_id,roadmap_id,created_at);
CREATE UNIQUE INDEX career_roadmap_generation_active ON career_roadmap_generations(tenant_id,subject_id,roadmap_id) WHERE status IN('awaiting_consent','running');
CREATE TABLE career_roadmap_generation_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL,request_key TEXT NOT NULL,
 intent_id UUID NOT NULL,run_id UUID REFERENCES career_roadmap_generations(id) ON DELETE SET NULL,
 PRIMARY KEY(tenant_id,subject_id,request_key)
);

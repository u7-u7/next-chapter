-- Ordering approval is not factual verification or complete resume coverage.
CREATE TABLE career_proposal_reviews (
 run_id UUID NOT NULL, revision INTEGER NOT NULL CHECK(revision BETWEEN 1 AND 50),
 tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 decisions JSONB NOT NULL CHECK(jsonb_typeof(decisions)='array' AND octet_length(decisions::text)<=65536),
 created_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(run_id,revision), UNIQUE(run_id,revision,tenant_id,subject_id),
 FOREIGN KEY(run_id,tenant_id,subject_id) REFERENCES career_composition_generations(id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE TABLE career_approved_compositions (
 id UUID PRIMARY KEY, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 run_id UUID NOT NULL, review_revision INTEGER NOT NULL,
 composition_id UUID NOT NULL, boundary_revision INTEGER NOT NULL,
 basis JSONB NOT NULL, block_order JSONB NOT NULL CHECK(jsonb_typeof(block_order)='array'),
 request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'), created_at TIMESTAMPTZ NOT NULL,
 UNIQUE(run_id,review_revision), UNIQUE(tenant_id,subject_id,request_key),
 FOREIGN KEY(run_id,review_revision,tenant_id,subject_id) REFERENCES career_proposal_reviews(run_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(composition_id,boundary_revision,tenant_id,subject_id) REFERENCES career_composition_snapshots(composition_id,revision,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE FUNCTION career_proposal_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 RAISE EXCEPTION 'proposal review and approved composition are immutable';
END $$;
CREATE TRIGGER career_proposal_review_immutable BEFORE UPDATE ON career_proposal_reviews FOR EACH ROW EXECUTE FUNCTION career_proposal_immutable();
CREATE TRIGGER career_approved_composition_immutable BEFORE UPDATE ON career_approved_compositions FOR EACH ROW EXECUTE FUNCTION career_proposal_immutable();

CREATE INDEX career_proposal_reviews_owner ON career_proposal_reviews(tenant_id,subject_id);
CREATE INDEX career_approved_composition_owner ON career_approved_compositions(tenant_id,subject_id,composition_id,created_at DESC);

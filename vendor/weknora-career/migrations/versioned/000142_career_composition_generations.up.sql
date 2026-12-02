-- Private generation: send authorization is durable and never replayable.
ALTER TABLE career_composition_snapshots ADD CONSTRAINT career_composition_snapshot_owner_revision UNIQUE(composition_id,revision,tenant_id,subject_id);
CREATE TABLE career_composition_generations (
 id UUID PRIMARY KEY, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 composition_id UUID NOT NULL, boundary_revision INTEGER NOT NULL CHECK(boundary_revision BETWEEN 2 AND 50),
 model_id VARCHAR(256) NOT NULL CHECK(length(model_id)>0),
 model_digest CHAR(64) NOT NULL CHECK(model_digest ~ '^[0-9a-f]{64}$'),
 payload_digest CHAR(64) NOT NULL CHECK(payload_digest ~ '^[0-9a-f]{64}$'),
 consent_digest CHAR(64) NOT NULL CHECK(consent_digest ~ '^[0-9a-f]{64}$'),
 status TEXT NOT NULL CHECK(status IN ('queued','running','succeeded','failed','cancelled','timed_out','unknown')),
 attempt INTEGER NOT NULL CHECK(attempt BETWEEN 1 AND 5), parent_run_id UUID,
 created_at TIMESTAMPTZ NOT NULL, consented_at TIMESTAMPTZ NOT NULL,
 started_at TIMESTAMPTZ, finished_at TIMESTAMPTZ, deadline_at TIMESTAMPTZ NOT NULL, send_consumed_at TIMESTAMPTZ,
 error_code VARCHAR(64) NOT NULL DEFAULT '' CHECK(error_code IN ('','cancelled','queue_timeout','access_revoked','source_changed','configuration_changed','model_unavailable','model_failed','invalid_model_output','model_timeout','model_canceled','delivery_unknown','capacity_limit')), has_proposal BOOLEAN NOT NULL DEFAULT FALSE,
 membership_id BIGINT NOT NULL, membership_updated_at TIMESTAMPTZ NOT NULL, user_updated_at TIMESTAMPTZ NOT NULL,
 lease_token VARCHAR(64) NOT NULL DEFAULT '', next_dispatch_at TIMESTAMPTZ NOT NULL, dispatches INTEGER NOT NULL DEFAULT 0 CHECK(dispatches BETWEEN 0 AND 100),
 UNIQUE(id,tenant_id,subject_id), UNIQUE(id,composition_id,boundary_revision,tenant_id,subject_id),
 UNIQUE(tenant_id,subject_id,consent_digest), UNIQUE(parent_run_id),
 FOREIGN KEY(composition_id,boundary_revision,tenant_id,subject_id) REFERENCES career_composition_snapshots(composition_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(parent_run_id,tenant_id,subject_id) REFERENCES career_composition_generations(id,tenant_id,subject_id),
 CHECK((status IN ('queued','running') AND finished_at IS NULL) OR (status NOT IN ('queued','running') AND finished_at IS NOT NULL)),
 CHECK(status NOT IN ('queued','failed','timed_out') OR send_consumed_at IS NULL),
 CHECK((status='running' AND length(lease_token)>0 AND started_at IS NOT NULL) OR (status<>'running' AND lease_token='')),
 CHECK(status<>'unknown' OR send_consumed_at IS NOT NULL),
 CHECK(status<>'succeeded' OR (send_consumed_at IS NOT NULL AND has_proposal)),
 CHECK(NOT has_proposal OR status='succeeded')
);
CREATE INDEX career_generation_owner ON career_composition_generations(tenant_id,subject_id,created_at DESC,id DESC);
CREATE INDEX career_generation_dispatch ON career_composition_generations(status,deadline_at,next_dispatch_at);
CREATE TABLE career_composition_proposals (
 run_id UUID PRIMARY KEY, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 composition_id UUID NOT NULL, boundary_revision INTEGER NOT NULL,
 canonical_json BYTEA NOT NULL, byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 65536), created_at TIMESTAMPTZ NOT NULL,
 CHECK(octet_length(canonical_json)=byte_size),
 FOREIGN KEY(run_id,composition_id,boundary_revision,tenant_id,subject_id)
 REFERENCES career_composition_generations(id,composition_id,boundary_revision,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE TABLE career_composition_generation_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE, subject_id VARCHAR(512) NOT NULL,
 request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'), fingerprint VARCHAR(64) NOT NULL,
 consent_digest CHAR(64) NOT NULL CHECK(consent_digest ~ '^[0-9a-f]{64}$'),
 UNIQUE(tenant_id,subject_id,consent_digest),
 run_id UUID REFERENCES career_composition_generations(id) ON DELETE SET NULL,
 PRIMARY KEY(tenant_id,subject_id,request_key),
 FOREIGN KEY(run_id,tenant_id,subject_id) REFERENCES career_composition_generations(id,tenant_id,subject_id)
);
CREATE FUNCTION career_generation_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 UPDATE career_composition_generation_receipts SET run_id=NULL,fingerprint='' WHERE run_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;
 RETURN OLD;
END $$;
CREATE TRIGGER career_generation_tombstone_before_delete BEFORE DELETE ON career_composition_generations FOR EACH ROW EXECUTE FUNCTION career_generation_tombstone();
CREATE FUNCTION career_generation_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (to_jsonb(NEW)-ARRAY['status','started_at','finished_at','deadline_at','send_consumed_at','error_code','has_proposal','lease_token','next_dispatch_at','dispatches']) IS DISTINCT FROM
    (to_jsonb(OLD)-ARRAY['status','started_at','finished_at','deadline_at','send_consumed_at','error_code','has_proposal','lease_token','next_dispatch_at','dispatches']) THEN
  RAISE EXCEPTION 'private generation binding is immutable';
 END IF;
 IF OLD.send_consumed_at IS NOT NULL AND NEW.send_consumed_at IS DISTINCT FROM OLD.send_consumed_at THEN RAISE EXCEPTION 'send authorization cannot be reset'; END IF;
 IF OLD.status NOT IN ('queued','running') AND NEW IS DISTINCT FROM OLD THEN RAISE EXCEPTION 'terminal generation is immutable'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_generation_guard_before_update BEFORE UPDATE ON career_composition_generations FOR EACH ROW EXECUTE FUNCTION career_generation_guard();
CREATE FUNCTION career_generation_proposal_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='UPDATE' THEN RAISE EXCEPTION 'private proposal is immutable'; END IF;
 IF NOT EXISTS(SELECT 1 FROM career_composition_generations WHERE id=NEW.run_id AND tenant_id=NEW.tenant_id AND subject_id=NEW.subject_id AND composition_id=NEW.composition_id AND boundary_revision=NEW.boundary_revision AND status='succeeded' AND send_consumed_at IS NOT NULL AND has_proposal) THEN
  RAISE EXCEPTION 'proposal requires successful bound generation';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_generation_proposal_guard_before_write BEFORE INSERT OR UPDATE ON career_composition_proposals FOR EACH ROW EXECUTE FUNCTION career_generation_proposal_guard();

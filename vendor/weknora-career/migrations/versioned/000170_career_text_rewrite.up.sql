-- Nonrolling: stop old API/workers. The empty operation remains legacy ordering.
LOCK TABLE career_composition_generation_intents,career_composition_generations,career_composition_generation_slots,career_proposal_reviews,career_approved_compositions IN ACCESS EXCLUSIVE MODE;
CREATE FUNCTION career_rewrite_targets_valid(targets JSONB) RETURNS BOOLEAN LANGUAGE plpgsql IMMUTABLE AS $$ BEGIN
 IF targets IS NULL OR jsonb_typeof(targets)<>'array' OR jsonb_array_length(targets) NOT BETWEEN 1 AND 20 THEN RETURN false;END IF;
 IF EXISTS(SELECT 1 FROM jsonb_array_elements(targets) v WHERE jsonb_typeof(v)<>'string' OR v#>>'{}' !~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' OR v#>>'{}'='00000000-0000-0000-0000-000000000000') THEN RETURN false;END IF;
 RETURN (SELECT count(*)=count(DISTINCT value) FROM jsonb_array_elements(targets));
EXCEPTION WHEN OTHERS THEN RETURN false;
END $$;
ALTER TABLE career_composition_generations ADD COLUMN operation TEXT NOT NULL DEFAULT '' CHECK(operation IN('','rewrite')), ADD COLUMN rewrite_target_ids JSONB, ADD COLUMN base_approved_id UUID, ADD COLUMN protocol_digest VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE career_composition_generations ADD CONSTRAINT career_generation_rewrite_shape CHECK((operation='' AND rewrite_target_ids IS NULL AND base_approved_id IS NULL AND protocol_digest='') OR(operation='rewrite' AND career_rewrite_targets_valid(rewrite_target_ids) AND protocol_digest ~ '^[0-9a-f]{64}$'));
ALTER TABLE career_composition_generation_intents ADD COLUMN operation TEXT NOT NULL DEFAULT '' CHECK(operation IN('','rewrite')), ADD COLUMN rewrite_target_ids JSONB, ADD COLUMN base_approved_id UUID, ADD COLUMN protocol_digest VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE career_composition_generation_intents ADD CONSTRAINT career_intent_rewrite_shape CHECK((operation='' AND rewrite_target_ids IS NULL AND base_approved_id IS NULL AND protocol_digest='') OR(operation='rewrite' AND career_rewrite_targets_valid(rewrite_target_ids) AND protocol_digest ~ '^[0-9a-f]{64}$'));
ALTER TABLE career_approved_compositions ADD COLUMN operation TEXT NOT NULL DEFAULT '' CHECK(operation IN('','rewrite')), ADD COLUMN base_approved_id UUID, ADD COLUMN rewrite_json BYTEA, ADD COLUMN rewrite_digest VARCHAR(64) NOT NULL DEFAULT '', ADD COLUMN rewrite_byte_size BIGINT NOT NULL DEFAULT 0;
ALTER TABLE career_approved_compositions ADD CONSTRAINT career_approved_rewrite_shape CHECK((operation='' AND base_approved_id IS NULL AND rewrite_json IS NULL AND rewrite_digest='' AND rewrite_byte_size=0) OR(operation='rewrite' AND rewrite_json IS NOT NULL AND rewrite_byte_size BETWEEN 1 AND 1048576 AND octet_length(rewrite_json)=rewrite_byte_size AND rewrite_digest ~ '^[0-9a-f]{64}$' AND encode(sha256(rewrite_json),'hex')=rewrite_digest));
ALTER TABLE career_approved_compositions ADD CONSTRAINT career_approved_rewrite_owner UNIQUE(id,composition_id,boundary_revision,tenant_id,subject_id);
ALTER TABLE career_composition_generation_intents ADD CONSTRAINT career_intent_base_approved FOREIGN KEY(base_approved_id,composition_id,boundary_revision,tenant_id,subject_id) REFERENCES career_approved_compositions(id,composition_id,boundary_revision,tenant_id,subject_id) ON DELETE CASCADE;
ALTER TABLE career_composition_generations ADD CONSTRAINT career_generation_base_approved FOREIGN KEY(base_approved_id,composition_id,boundary_revision,tenant_id,subject_id) REFERENCES career_approved_compositions(id,composition_id,boundary_revision,tenant_id,subject_id) ON DELETE CASCADE;
ALTER TABLE career_approved_compositions ADD CONSTRAINT career_approved_base_approved FOREIGN KEY(base_approved_id,composition_id,boundary_revision,tenant_id,subject_id) REFERENCES career_approved_compositions(id,composition_id,boundary_revision,tenant_id,subject_id) ON DELETE CASCADE;
ALTER TABLE career_composition_generations ADD CONSTRAINT career_generation_operation_owner UNIQUE(id,tenant_id,subject_id,operation), ADD CONSTRAINT career_generation_operation_head UNIQUE(id,composition_id,tenant_id,subject_id,operation);
ALTER TABLE career_composition_generations ADD CONSTRAINT career_generation_parent_operation FOREIGN KEY(parent_run_id,tenant_id,subject_id,operation) REFERENCES career_composition_generations(id,tenant_id,subject_id,operation);
ALTER TABLE career_composition_generation_slots ADD COLUMN operation TEXT NOT NULL DEFAULT '' CHECK(operation IN('','rewrite'));
DO $$ DECLARE c TEXT; BEGIN
 FOR c IN SELECT conname FROM pg_constraint WHERE conrelid='career_composition_generation_slots'::regclass AND confrelid='career_composition_generations'::regclass AND contype='f' LOOP
  EXECUTE format('ALTER TABLE career_composition_generation_slots DROP CONSTRAINT %I',c);
 END LOOP;
END $$;
ALTER TABLE career_composition_generation_slots DROP CONSTRAINT career_composition_generation_slots_pkey;
ALTER TABLE career_composition_generation_slots ADD PRIMARY KEY(tenant_id,subject_id,composition_id,operation), ADD CONSTRAINT career_generation_slot_operation_head FOREIGN KEY(head_run_id,composition_id,tenant_id,subject_id,operation) REFERENCES career_composition_generations(id,composition_id,tenant_id,subject_id,operation) DEFERRABLE INITIALLY DEFERRED;
CREATE FUNCTION career_approved_rewrite_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN;
BEGIN
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_composition_generations WHERE id=$1 AND tenant_id=$2 AND subject_id=$3 AND composition_id=$4 AND boundary_revision=$5 AND operation=$6 AND base_approved_id IS NOT DISTINCT FROM $7)',TG_TABLE_SCHEMA) INTO valid USING NEW.run_id,NEW.tenant_id,NEW.subject_id,NEW.composition_id,NEW.boundary_revision,NEW.operation,NEW.base_approved_id;
 IF NOT valid THEN RAISE EXCEPTION 'approved operation and base binding invalid';END IF;
 IF NEW.base_approved_id IS NOT NULL THEN
  IF NEW.base_approved_id=NEW.id THEN RAISE EXCEPTION 'approved base cycle';END IF;
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_approved_compositions WHERE id=$1 AND tenant_id=$2 AND subject_id=$3 AND composition_id=$4 AND boundary_revision=$5 AND basis=$6)',TG_TABLE_SCHEMA) INTO valid USING NEW.base_approved_id,NEW.tenant_id,NEW.subject_id,NEW.composition_id,NEW.boundary_revision,NEW.basis;
  IF NOT valid THEN RAISE EXCEPTION 'approved base scope invalid';END IF;
 END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_approved_rewrite_guard BEFORE INSERT ON career_approved_compositions FOR EACH ROW EXECUTE FUNCTION career_approved_rewrite_guard();
REVOKE ALL ON FUNCTION career_rewrite_targets_valid(JSONB),career_approved_rewrite_guard() FROM PUBLIC;
CREATE FUNCTION career_rewrite_consumption_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN;
BEGIN
 IF NEW.operation<>'rewrite' OR NEW.consumed_at IS NULL THEN RETURN NEW;END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_composition_generations WHERE id=$1 AND tenant_id=$2 AND subject_id=$3 AND composition_id=$4 AND boundary_revision=$5 AND operation=$6 AND rewrite_target_ids=$7 AND base_approved_id IS NOT DISTINCT FROM $8 AND protocol_digest=$9 AND payload_digest=$10 AND model_digest=$11 AND model_id=$12)',TG_TABLE_SCHEMA) INTO valid USING NEW.run_id,NEW.tenant_id,NEW.subject_id,NEW.composition_id,NEW.boundary_revision,NEW.operation,NEW.rewrite_target_ids,NEW.base_approved_id,NEW.protocol_digest,NEW.payload_digest,NEW.model_digest,NEW.model_id;
 IF NOT valid THEN RAISE EXCEPTION 'rewrite consent/run binding invalid';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_rewrite_consumption_guard BEFORE UPDATE ON career_composition_generation_intents FOR EACH ROW EXECUTE FUNCTION career_rewrite_consumption_guard();
REVOKE ALL ON FUNCTION career_rewrite_consumption_guard() FROM PUBLIC;

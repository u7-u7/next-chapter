DO $$ BEGIN
 LOCK TABLE career_composition_generations, career_composition_generation_intents IN ACCESS EXCLUSIVE MODE;
ALTER TABLE career_composition_generations ADD CONSTRAINT career_generation_slot_head_owner UNIQUE(id,composition_id,tenant_id,subject_id);
-- Bind each disclosure to the current serialized generation history.
CREATE TABLE career_composition_generation_slots (
 tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 composition_id UUID NOT NULL,
 epoch BIGINT NOT NULL DEFAULT 0 CHECK(epoch>=0), head_run_id UUID,
 legacy_blocked BOOLEAN NOT NULL DEFAULT FALSE,
 PRIMARY KEY(tenant_id,subject_id,composition_id),
 FOREIGN KEY(composition_id,tenant_id,subject_id)
 REFERENCES career_compositions(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(head_run_id,composition_id,tenant_id,subject_id)
 REFERENCES career_composition_generations(id,composition_id,tenant_id,subject_id) DEFERRABLE INITIALLY DEFERRED,
 CHECK((epoch=0 AND head_run_id IS NULL) OR (epoch>0 AND head_run_id IS NOT NULL))
);
-- Never guess which legacy root is safe: even a successful latest timestamp
-- cannot hide another root whose provider delivery is unknown.
INSERT INTO career_composition_generation_slots(tenant_id,subject_id,composition_id,legacy_blocked)
 SELECT DISTINCT tenant_id,subject_id,composition_id,TRUE FROM career_composition_generations;
ALTER TABLE career_composition_generation_intents ADD COLUMN expected_slot_epoch BIGINT CHECK(expected_slot_epoch>=0);
ALTER TABLE career_composition_generation_intents ADD COLUMN expected_head_run_id UUID;
-- NULL epoch on old intents is deliberate: unconsumed legacy disclosures cannot
-- authorize new work, while already-consumed same-key history remains readable.

END $$;

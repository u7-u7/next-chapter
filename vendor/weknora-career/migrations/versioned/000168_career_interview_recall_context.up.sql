-- Nonrolling: stop old API/workers before applying; old protocol fingerprints
-- must never consume optional recall provenance as ordinary manual memory.
LOCK TABLE career_interview_intent_memory_links,career_interview_run_memory_links,career_interview_session_memory_links,career_memory_projections IN ACCESS EXCLUSIVE MODE;
ALTER TABLE career_interview_intent_memory_links ADD CONSTRAINT career_intent_memory_projection_owner UNIQUE(intent_id,session_id,tenant_id,subject_id,memory_id,memory_revision);
ALTER TABLE career_interview_run_memory_links ADD CONSTRAINT career_run_memory_projection_owner UNIQUE(run_id,session_id,tenant_id,subject_id,memory_id,memory_revision);
ALTER TABLE career_interview_session_memory_links ADD CONSTRAINT career_session_memory_projection_owner UNIQUE(session_id,tenant_id,subject_id,memory_id,memory_revision,run_id);
CREATE TABLE career_interview_intent_projection_links (
 intent_id UUID NOT NULL,session_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,memory_id UUID NOT NULL,memory_revision BIGINT NOT NULL,
 query_id UUID NOT NULL,projection_id UUID NOT NULL,purpose TEXT NOT NULL CHECK(purpose='interview_practice'),use_until TIMESTAMPTZ NOT NULL,selected BOOLEAN NOT NULL,
 PRIMARY KEY(intent_id,memory_id,memory_revision,query_id,projection_id),
 FOREIGN KEY(intent_id,session_id,tenant_id,subject_id,memory_id,memory_revision) REFERENCES career_interview_intent_memory_links(intent_id,session_id,tenant_id,subject_id,memory_id,memory_revision) ON DELETE CASCADE,
 FOREIGN KEY(projection_id,tenant_id,subject_id) REFERENCES career_memory_projections(id,tenant_id,subject_id)
);
CREATE INDEX career_intent_projection_ref ON career_interview_intent_projection_links(projection_id,tenant_id,subject_id);
CREATE TRIGGER career_intent_projection_immutable BEFORE UPDATE ON career_interview_intent_projection_links FOR EACH ROW EXECUTE FUNCTION career_memory_context_immutable();
CREATE TABLE career_interview_run_projection_links (
 run_id UUID NOT NULL,session_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,memory_id UUID NOT NULL,memory_revision BIGINT NOT NULL,
 query_id UUID NOT NULL,projection_id UUID NOT NULL,purpose TEXT NOT NULL CHECK(purpose='interview_practice'),use_until TIMESTAMPTZ NOT NULL,selected BOOLEAN NOT NULL,
 PRIMARY KEY(run_id,memory_id,memory_revision,query_id,projection_id),
 FOREIGN KEY(run_id,session_id,tenant_id,subject_id,memory_id,memory_revision) REFERENCES career_interview_run_memory_links(run_id,session_id,tenant_id,subject_id,memory_id,memory_revision) ON DELETE CASCADE,
 FOREIGN KEY(projection_id,tenant_id,subject_id) REFERENCES career_memory_projections(id,tenant_id,subject_id)
);
CREATE INDEX career_run_projection_ref ON career_interview_run_projection_links(projection_id,tenant_id,subject_id);
CREATE TRIGGER career_run_projection_immutable BEFORE UPDATE ON career_interview_run_projection_links FOR EACH ROW EXECUTE FUNCTION career_memory_context_immutable();
CREATE TABLE career_interview_session_projection_links (
 session_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,memory_id UUID NOT NULL,memory_revision BIGINT NOT NULL,
 run_id UUID NOT NULL,query_id UUID NOT NULL,projection_id UUID NOT NULL,purpose TEXT NOT NULL CHECK(purpose='interview_practice'),use_until TIMESTAMPTZ NOT NULL,selected BOOLEAN NOT NULL,
 PRIMARY KEY(session_id,memory_id,memory_revision,run_id,query_id,projection_id),
 FOREIGN KEY(session_id,tenant_id,subject_id,memory_id,memory_revision,run_id) REFERENCES career_interview_session_memory_links(session_id,tenant_id,subject_id,memory_id,memory_revision,run_id) ON DELETE CASCADE,
 FOREIGN KEY(projection_id,tenant_id,subject_id) REFERENCES career_memory_projections(id,tenant_id,subject_id)
);
CREATE INDEX career_session_projection_ref ON career_interview_session_projection_links(projection_id,tenant_id,subject_id);
CREATE TRIGGER career_session_projection_immutable BEFORE UPDATE ON career_interview_session_projection_links FOR EACH ROW EXECUTE FUNCTION career_memory_context_immutable();
CREATE FUNCTION career_interview_projection_link_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN;
BEGIN
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_memory_projections WHERE id=$1 AND tenant_id=$2 AND subject_id=$3 AND memory_id=$4 AND memory_revision=$5 AND purpose=$6 AND use_until=$7 AND retired_at IS NULL AND ready_at IS NOT NULL AND use_until>clock_timestamp())',TG_TABLE_SCHEMA) INTO valid USING NEW.projection_id,NEW.tenant_id,NEW.subject_id,NEW.memory_id,NEW.memory_revision,NEW.purpose,NEW.use_until;
 IF NOT valid THEN RAISE EXCEPTION 'projection lineage grant mismatch';END IF;
 IF TG_TABLE_NAME='career_interview_intent_projection_links' THEN
  IF NEW.selected THEN
   EXECUTE format('SELECT EXISTS(SELECT 1 FROM %1$I.career_memory_recalls q JOIN %1$I.career_memory_recall_selections s ON s.query_id=q.id AND s.projection_id=$2 JOIN %1$I.career_memory_projections p ON p.id=s.projection_id WHERE q.id=$1 AND q.tenant_id=$3 AND q.subject_id=$4 AND q.status=''succeeded'' AND q.expires_at>clock_timestamp() AND q.purpose=$5 AND q.recipient_digest=p.recipient_digest AND q.candidates @> jsonb_build_array(jsonb_build_object(''projection_id'',$2::text)))',TG_TABLE_SCHEMA) INTO valid USING NEW.query_id,NEW.projection_id,NEW.tenant_id,NEW.subject_id,NEW.purpose;
  ELSE
   EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_interview_session_projection_links WHERE session_id=$1 AND tenant_id=$2 AND subject_id=$3 AND memory_id=$4 AND memory_revision=$5 AND query_id=$6 AND projection_id=$7 AND purpose=$8 AND use_until=$9)',TG_TABLE_SCHEMA) INTO valid USING NEW.session_id,NEW.tenant_id,NEW.subject_id,NEW.memory_id,NEW.memory_revision,NEW.query_id,NEW.projection_id,NEW.purpose,NEW.use_until;
  END IF;
 ELSIF TG_TABLE_NAME='career_interview_run_projection_links' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %1$I.career_interview_intent_projection_links p JOIN %1$I.career_interview_generation_runs r ON r.intent_id=p.intent_id WHERE r.id=$1 AND p.session_id=$2 AND p.tenant_id=$3 AND p.subject_id=$4 AND p.memory_id=$5 AND p.memory_revision=$6 AND p.query_id=$7 AND p.projection_id=$8 AND p.purpose=$9 AND p.use_until=$10 AND p.selected=$11)',TG_TABLE_SCHEMA) INTO valid USING NEW.run_id,NEW.session_id,NEW.tenant_id,NEW.subject_id,NEW.memory_id,NEW.memory_revision,NEW.query_id,NEW.projection_id,NEW.purpose,NEW.use_until,NEW.selected;
 ELSE
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_interview_run_projection_links WHERE run_id=$1 AND session_id=$2 AND tenant_id=$3 AND subject_id=$4 AND memory_id=$5 AND memory_revision=$6 AND query_id=$7 AND projection_id=$8 AND purpose=$9 AND use_until=$10 AND selected=$11)',TG_TABLE_SCHEMA) INTO valid USING NEW.run_id,NEW.session_id,NEW.tenant_id,NEW.subject_id,NEW.memory_id,NEW.memory_revision,NEW.query_id,NEW.projection_id,NEW.purpose,NEW.use_until,NEW.selected;
 END IF;
 IF NOT valid THEN RAISE EXCEPTION 'projection lineage provenance mismatch';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_intent_projection_guard BEFORE INSERT ON career_interview_intent_projection_links FOR EACH ROW EXECUTE FUNCTION career_interview_projection_link_guard();
REVOKE ALL ON TABLE career_interview_intent_projection_links FROM PUBLIC;
CREATE TRIGGER career_run_projection_guard BEFORE INSERT ON career_interview_run_projection_links FOR EACH ROW EXECUTE FUNCTION career_interview_projection_link_guard();
REVOKE ALL ON TABLE career_interview_run_projection_links FROM PUBLIC;
CREATE TRIGGER career_session_projection_guard BEFORE INSERT ON career_interview_session_projection_links FOR EACH ROW EXECUTE FUNCTION career_interview_projection_link_guard();
REVOKE ALL ON TABLE career_interview_session_projection_links FROM PUBLIC;
REVOKE ALL ON FUNCTION career_interview_projection_link_guard() FROM PUBLIC;
-- Final transitions also consult the database clock: a host clock or a slow
-- statement may not extend the granted context past its absolute cutoff.
CREATE FUNCTION career_interview_projection_deadline_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE expired BOOLEAN;
BEGIN
 IF NEW.context_erased_at IS NOT NULL THEN RETURN NEW;END IF;
 IF TG_TABLE_NAME='career_interview_generation_intents' THEN
  IF OLD.consumed_at IS NOT NULL OR NEW.consumed_at IS NULL THEN RETURN NEW;END IF;
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_interview_intent_projection_links WHERE intent_id=$1 AND use_until<=clock_timestamp())',TG_TABLE_SCHEMA) INTO expired USING NEW.id;
 ELSE
  IF NEW.status NOT IN('queued','running','succeeded') THEN RETURN NEW;END IF;
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_interview_run_projection_links WHERE run_id=$1 AND (use_until<=clock_timestamp() OR use_until<$2))',TG_TABLE_SCHEMA) INTO expired USING NEW.id,NEW.deadline_at;
 END IF;
 IF expired THEN RAISE EXCEPTION 'interview projection deadline elapsed';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_interview_projection_deadline BEFORE UPDATE ON career_interview_generation_intents FOR EACH ROW EXECUTE FUNCTION career_interview_projection_deadline_guard();
CREATE TRIGGER career_interview_projection_deadline BEFORE UPDATE ON career_interview_generation_runs FOR EACH ROW EXECUTE FUNCTION career_interview_projection_deadline_guard();
REVOKE ALL ON FUNCTION career_interview_projection_deadline_guard() FROM PUBLIC;

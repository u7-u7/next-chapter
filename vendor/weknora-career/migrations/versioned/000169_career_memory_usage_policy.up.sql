-- Nonrolling: stop every old API and worker sharing this database first.
-- Missing legacy policy means private storage only; never rewrite/backfill it.
LOCK TABLE career_memories,career_memory_snapshots,career_memory_projections,career_interview_generation_intents,career_interview_generation_runs IN ACCESS EXCLUSIVE MODE;
CREATE FUNCTION career_memory_usage_policy_valid(body JSONB) RETURNS BOOLEAN LANGUAGE plpgsql IMMUTABLE AS $$
DECLARE p JSONB; until_at TIMESTAMPTZ; updated TIMESTAMPTZ; count_all INTEGER; count_unique INTEGER;
BEGIN
 IF NOT(body ? 'usage_policy') THEN RETURN true;END IF;
 p:=body->'usage_policy';
 IF jsonb_typeof(p)<>'object' OR (SELECT count(*) FROM jsonb_object_keys(p))<>2 OR NOT(p ? 'purposes' AND p ? 'use_until') OR body->>'status' IS DISTINCT FROM 'confirmed' OR jsonb_typeof(p->'purposes')<>'array' OR jsonb_typeof(p->'use_until')<>'string' OR p->>'use_until' !~ '^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,9})?Z$' THEN RETURN false;END IF;
 SELECT count(*),count(DISTINCT value) INTO count_all,count_unique FROM jsonb_array_elements(p->'purposes');
 IF count_all NOT BETWEEN 1 AND 3 OR count_all<>count_unique OR EXISTS(SELECT 1 FROM jsonb_array_elements(p->'purposes') v WHERE jsonb_typeof(v)<>'string' OR v#>>'{}' NOT IN('interview_practice','learning_plan','career_coaching')) THEN RETURN false;END IF;
 until_at:=(p->>'use_until')::timestamptz;updated:=(body->>'updated_at')::timestamptz;
 RETURN updated IS NOT NULL AND until_at>updated AND until_at<=updated+interval '720 hours';
EXCEPTION WHEN OTHERS THEN RETURN false;
END $$;
ALTER TABLE career_memory_snapshots ADD CONSTRAINT career_memory_usage_policy_shape CHECK(career_memory_usage_policy_valid(content));
CREATE FUNCTION career_memory_usage_snapshot_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE until_at TIMESTAMPTZ;
BEGIN
 IF NEW.content ? 'usage_policy' THEN
  IF NOT career_memory_usage_policy_valid(NEW.content) THEN RAISE EXCEPTION 'native memory policy invalid';END IF;
  until_at:=(NEW.content->'usage_policy'->>'use_until')::timestamptz;
  IF until_at<=clock_timestamp() OR until_at>clock_timestamp()+interval '720 hours' THEN RAISE EXCEPTION 'native memory policy confirmation expired';END IF;
 END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_memory_usage_snapshot_guard BEFORE INSERT ON career_memory_snapshots FOR EACH ROW EXECUTE FUNCTION career_memory_usage_snapshot_guard();
CREATE FUNCTION career_memory_usage_grant_valid(schema_name TEXT,memory UUID,rev BIGINT,tenant BIGINT,subject TEXT,purpose_name TEXT,until_at TIMESTAMPTZ) RETURNS BOOLEAN LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN;
BEGIN
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %1$I.career_memories m JOIN %1$I.career_memory_snapshots v ON v.memory_id=m.id AND v.revision=m.current_revision AND v.tenant_id=m.tenant_id AND v.subject_id=m.subject_id WHERE m.id=$1 AND m.current_revision=$2 AND m.tenant_id=$3 AND m.subject_id=$4 AND v.content->>''status''=''confirmed'' AND v.content ? ''usage_policy'' AND %1$I.career_memory_usage_policy_valid(v.content) AND v.content->''usage_policy''->''purposes'' @> to_jsonb(ARRAY[$5]::text[]) AND (v.content->''usage_policy''->>''use_until'')::timestamptz>= $6 AND $6>clock_timestamp())',schema_name) INTO valid USING memory,rev,tenant,subject,purpose_name,until_at;
 RETURN valid;
END $$;
CREATE FUNCTION career_memory_usage_projection_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='UPDATE' AND (OLD.send_started_at IS NOT NULL OR NEW.send_started_at IS NULL) THEN RETURN NEW;END IF;
 IF NOT career_memory_usage_grant_valid(TG_TABLE_SCHEMA,NEW.memory_id,NEW.memory_revision,NEW.tenant_id,NEW.subject_id,NEW.purpose,NEW.use_until) THEN RAISE EXCEPTION 'projection exceeds native memory policy';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_memory_usage_projection_guard BEFORE INSERT OR UPDATE ON career_memory_projections FOR EACH ROW EXECUTE FUNCTION career_memory_usage_projection_guard();
CREATE FUNCTION career_memory_usage_intent_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NOT career_memory_usage_grant_valid(TG_TABLE_SCHEMA,NEW.memory_id,NEW.memory_revision,NEW.tenant_id,NEW.subject_id,NEW.purpose,NEW.use_until) THEN RAISE EXCEPTION 'projection preview exceeds native memory policy';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_memory_usage_intent_guard BEFORE INSERT ON career_memory_projection_intents FOR EACH ROW EXECUTE FUNCTION career_memory_usage_intent_guard();
CREATE FUNCTION career_memory_usage_context_valid(schema_name TEXT,kind TEXT,target UUID,until_at TIMESTAMPTZ) RETURNS BOOLEAN LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN;
BEGIN
 EXECUTE format('SELECT NOT EXISTS(SELECT 1 FROM %1$I.career_interview_%2$s_memory_links l WHERE l.%2$s_id=$1 AND NOT %1$I.career_memory_usage_grant_valid($3,l.memory_id,l.memory_revision,l.tenant_id,l.subject_id,''interview_practice'',$2))',schema_name,kind) INTO valid USING target,until_at,schema_name;
 RETURN valid;
END $$;
CREATE FUNCTION career_memory_usage_context_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE kind TEXT;until_at TIMESTAMPTZ;
BEGIN
 IF NEW.context_erased_at IS NOT NULL THEN RETURN NEW;END IF;
 IF TG_TABLE_NAME='career_interview_generation_intents' THEN
  IF OLD.consumed_at IS NOT NULL OR NEW.consumed_at IS NULL THEN RETURN NEW;END IF;kind:='intent';until_at:=NEW.expires_at;
 ELSE
  IF NEW.status NOT IN('queued','running','succeeded') THEN RETURN NEW;END IF;kind:='run';until_at:=NEW.deadline_at;
 END IF;
 IF NOT career_memory_usage_context_valid(TG_TABLE_SCHEMA,kind,NEW.id,until_at) THEN RAISE EXCEPTION 'native memory context permission changed';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_memory_usage_context_guard BEFORE UPDATE ON career_interview_generation_intents FOR EACH ROW EXECUTE FUNCTION career_memory_usage_context_guard();
CREATE TRIGGER career_memory_usage_context_guard BEFORE UPDATE ON career_interview_generation_runs FOR EACH ROW EXECUTE FUNCTION career_memory_usage_context_guard();
CREATE FUNCTION career_memory_usage_link_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE until_at TIMESTAMPTZ;parent_id UUID;
BEGIN
 IF TG_TABLE_NAME='career_interview_intent_memory_links' THEN parent_id:=NEW.intent_id;EXECUTE format('SELECT expires_at FROM %I.career_interview_generation_intents WHERE id=$1',TG_TABLE_SCHEMA) INTO until_at USING parent_id;
 ELSE parent_id:=NEW.run_id;EXECUTE format('SELECT deadline_at FROM %I.career_interview_generation_runs WHERE id=$1',TG_TABLE_SCHEMA) INTO until_at USING parent_id;END IF;
 IF until_at IS NULL OR NOT career_memory_usage_grant_valid(TG_TABLE_SCHEMA,NEW.memory_id,NEW.memory_revision,NEW.tenant_id,NEW.subject_id,'interview_practice',until_at) THEN RAISE EXCEPTION 'native memory link permission invalid';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_memory_usage_link_guard BEFORE INSERT ON career_interview_intent_memory_links FOR EACH ROW EXECUTE FUNCTION career_memory_usage_link_guard();
CREATE TRIGGER career_memory_usage_link_guard BEFORE INSERT ON career_interview_run_memory_links FOR EACH ROW EXECUTE FUNCTION career_memory_usage_link_guard();
-- Old confirmed nil-policy rows are never upgraded into permission. Keep their
-- outbox identities to finish cleanup; 167 retirement triggers erase query text.
UPDATE career_memory_projections p SET retired_at=clock_timestamp(),cleanup_state='pending',next_check_at=clock_timestamp()
 WHERE retired_at IS NULL AND NOT career_memory_usage_grant_valid(current_schema(),p.memory_id,p.memory_revision,p.tenant_id,p.subject_id,p.purpose,p.use_until);
REVOKE ALL ON FUNCTION career_memory_usage_policy_valid(JSONB),career_memory_usage_snapshot_guard(),career_memory_usage_grant_valid(TEXT,UUID,BIGINT,BIGINT,TEXT,TEXT,TIMESTAMPTZ),career_memory_usage_projection_guard(),career_memory_usage_intent_guard(),career_memory_usage_context_valid(TEXT,TEXT,UUID,TIMESTAMPTZ),career_memory_usage_context_guard(),career_memory_usage_link_guard() FROM PUBLIC;

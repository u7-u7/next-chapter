CREATE TABLE career_preferences (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 revision BIGINT NOT NULL CHECK(revision>0),preferred_chat_model_id VARCHAR(256) NOT NULL DEFAULT '',
 allow_model_transmission BOOLEAN NOT NULL DEFAULT false,allow_interview_memory BOOLEAN NOT NULL DEFAULT false,
 daily_model_call_limit INTEGER NOT NULL DEFAULT 0 CHECK(daily_model_call_limit BETWEEN 0 AND 10000),
 created_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(tenant_id,subject_id)
);
CREATE TABLE career_model_request_reservations (
 tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 operation TEXT NOT NULL CHECK(operation IN('composition','interview','roadmap')),run_id UUID NOT NULL,
 model_id VARCHAR(256) NOT NULL,uses_memory BOOLEAN NOT NULL,preferences_revision BIGINT NOT NULL CHECK(preferences_revision>0),
 utc_date DATE NOT NULL,reserved_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,subject_id,operation,run_id),
 FOREIGN KEY(tenant_id,subject_id) REFERENCES career_preferences(tenant_id,subject_id) ON DELETE CASCADE
);
CREATE INDEX career_request_budget_period ON career_model_request_reservations(tenant_id,subject_id,utc_date);

CREATE FUNCTION career_preferences_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE exists_parent BOOLEAN;
BEGIN
 IF TG_OP='DELETE' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.tenants WHERE id=$1)',TG_TABLE_SCHEMA) INTO exists_parent USING OLD.tenant_id;
  IF exists_parent THEN RAISE EXCEPTION 'private preferences retained; reset fields instead'; END IF;RETURN OLD;
 END IF;
 IF NEW.tenant_id<>OLD.tenant_id OR NEW.subject_id<>OLD.subject_id OR NEW.created_at<>OLD.created_at OR NEW.revision<>OLD.revision+1 OR NEW.updated_at<OLD.updated_at THEN RAISE EXCEPTION 'private preferences revision invalid'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_preferences_guard BEFORE UPDATE OR DELETE ON career_preferences FOR EACH ROW EXECUTE FUNCTION career_preferences_guard();

CREATE FUNCTION career_request_reservation_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE permitted BOOLEAN; daily_limit INTEGER;used BIGINT;exists_parent BOOLEAN;
BEGIN
 IF TG_OP='DELETE' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_preferences WHERE tenant_id=$1 AND subject_id=$2)',TG_TABLE_SCHEMA) INTO exists_parent USING OLD.tenant_id,OLD.subject_id;
  IF exists_parent THEN RAISE EXCEPTION 'private request reservation retained'; END IF;RETURN OLD;
 END IF;
 IF TG_OP='UPDATE' THEN RAISE EXCEPTION 'private request reservation immutable'; END IF;
 EXECUTE format('SELECT allow_model_transmission AND (NOT $3 OR allow_interview_memory),daily_model_call_limit FROM %I.career_preferences WHERE tenant_id=$1 AND subject_id=$2 AND revision=$4 FOR UPDATE',TG_TABLE_SCHEMA)
  INTO permitted,daily_limit USING NEW.tenant_id,NEW.subject_id,NEW.uses_memory,NEW.preferences_revision;
 IF permitted IS DISTINCT FROM true OR daily_limit IS NULL OR daily_limit<=0 OR NEW.utc_date<>(clock_timestamp() AT TIME ZONE 'UTC')::date THEN RAISE EXCEPTION 'private model request policy denied'; END IF;
 EXECUTE format('SELECT count(*) FROM %I.career_model_request_reservations WHERE tenant_id=$1 AND subject_id=$2 AND utc_date=$3',TG_TABLE_SCHEMA)
  INTO used USING NEW.tenant_id,NEW.subject_id,NEW.utc_date;
 IF used>=daily_limit THEN RAISE EXCEPTION 'private daily model request budget exhausted'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_request_reservation_guard BEFORE INSERT OR UPDATE OR DELETE ON career_model_request_reservations FOR EACH ROW EXECUTE FUNCTION career_request_reservation_guard();

-- The ledger survives run/source deletion. A new send marker must have its
-- current owner policy reservation; terminal/recovery updates never recharge.
CREATE FUNCTION career_preferences_send_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN;
BEGIN
 IF to_jsonb(OLD)->>TG_ARGV[1] IS NULL AND to_jsonb(NEW)->>TG_ARGV[1] IS NOT NULL THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %1$I.career_model_request_reservations r JOIN %1$I.career_preferences p ON p.tenant_id=r.tenant_id AND p.subject_id=r.subject_id WHERE r.tenant_id=$1 AND r.subject_id=$2 AND r.operation=$3 AND r.run_id=$4 AND r.model_id=$5 AND r.preferences_revision=p.revision AND p.allow_model_transmission AND (NOT r.uses_memory OR p.allow_interview_memory))',TG_TABLE_SCHEMA)
   INTO valid USING NEW.tenant_id,NEW.subject_id,TG_ARGV[0],NEW.id,NEW.model_id;
  IF NOT valid THEN RAISE EXCEPTION 'private model send requires current owner reservation'; END IF;
 END IF;RETURN NEW;
END $$;
CREATE FUNCTION career_install_preferences_guards() RETURNS void LANGUAGE plpgsql AS $$
DECLARE spec TEXT[];schema_name TEXT:=current_schema();relation REGCLASS;
BEGIN
 FOREACH spec SLICE 1 IN ARRAY ARRAY[
  ARRAY['career_composition_generations','composition','send_consumed_at'],
  ARRAY['career_interview_generation_runs','interview','send_consumed_at'],
  ARRAY['career_roadmap_generations','roadmap','consumed_at']]
 LOOP
  relation:=to_regclass(format('%I.%I',schema_name,spec[1]));
  IF relation IS NOT NULL AND NOT EXISTS(SELECT 1 FROM pg_catalog.pg_trigger WHERE tgrelid=relation AND tgname='career_preferences_send_guard') THEN
   EXECUTE format('CREATE TRIGGER career_preferences_send_guard BEFORE UPDATE ON %I.%I FOR EACH ROW EXECUTE FUNCTION %I.career_preferences_send_guard(%L,%L)',schema_name,spec[1],schema_name,spec[2],spec[3]);
  END IF;
 END LOOP;
END $$;
SELECT career_install_preferences_guards();
REVOKE ALL ON FUNCTION career_install_preferences_guards() FROM PUBLIC;
REVOKE ALL ON TABLE career_preferences,career_model_request_reservations FROM PUBLIC;

-- Nonrolling: stop old API/workers before configuring source retention.
CREATE TABLE career_retention_policies (
 tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 scope TEXT NOT NULL DEFAULT 'sources/v1' CHECK(scope='sources/v1'),
 revision BIGINT NOT NULL CHECK(revision>0),enabled BOOLEAN NOT NULL DEFAULT false,
 resume_days INTEGER NOT NULL CHECK(resume_days BETWEEN 0 AND 3650),
 job_days INTEGER NOT NULL CHECK(job_days BETWEEN 0 AND 3650),
 created_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL,
 deleted_sources BIGINT NOT NULL DEFAULT 0 CHECK(deleted_sources>=0),
 last_run_at TIMESTAMPTZ,last_safe_code TEXT NOT NULL DEFAULT '' CHECK(last_safe_code IN('','cleanup_failed')),
 scan_cursor VARCHAR(64) NOT NULL DEFAULT '' CHECK(scan_cursor='' OR scan_cursor ~ '^[0-9a-f]{64}$'),
 PRIMARY KEY(tenant_id,subject_id),
 FOREIGN KEY(tenant_id,subject_id) REFERENCES career_source_quotas(tenant_id,subject_id) ON DELETE CASCADE,
 CHECK(updated_at>=created_at)
);

-- Hash-only authorization: no source title, body, item list or raw idempotency key.
CREATE TABLE career_retention_previews (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 scope TEXT NOT NULL CHECK(scope='sources/v1'),expected_revision BIGINT NOT NULL CHECK(expected_revision>=0),
 resume_days INTEGER NOT NULL CHECK(resume_days BETWEEN 0 AND 3650),
 job_days INTEGER NOT NULL CHECK(job_days BETWEEN 0 AND 3650),
 digest CHAR(64) NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
 created_at TIMESTAMPTZ NOT NULL,expires_at TIMESTAMPTZ NOT NULL,
 consumed_at TIMESTAMPTZ,request_key CHAR(64),applied_revision BIGINT,
 automatic_cascade_consent BOOLEAN NOT NULL DEFAULT false,
 FOREIGN KEY(tenant_id,subject_id) REFERENCES career_source_quotas(tenant_id,subject_id) ON DELETE CASCADE,
 CHECK(expires_at>created_at AND expires_at<=created_at+interval '5 minutes'),
 CHECK((consumed_at IS NULL AND request_key IS NULL AND applied_revision IS NULL AND NOT automatic_cascade_consent)
  OR(consumed_at IS NOT NULL AND consumed_at>=created_at AND consumed_at<expires_at
   AND request_key IS NOT NULL AND request_key ~ '^[0-9a-f]{64}$'
   AND applied_revision IS NOT NULL AND applied_revision=expected_revision+1 AND automatic_cascade_consent)),
 UNIQUE(tenant_id,subject_id,request_key),UNIQUE(tenant_id,subject_id,applied_revision)
);
CREATE INDEX career_retention_preview_owner ON career_retention_previews(tenant_id,subject_id,created_at,id);
CREATE INDEX career_retention_preview_expired ON career_retention_previews(expires_at,id) WHERE consumed_at IS NULL;

CREATE TABLE career_retention_events (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN('resume','job')),
 root_hash CHAR(64) NOT NULL CHECK(root_hash ~ '^[0-9a-f]{64}$'),
 policy_revision BIGINT NOT NULL CHECK(policy_revision>0),deleted_at TIMESTAMPTZ NOT NULL,
 impact_counts JSONB NOT NULL CHECK(jsonb_typeof(impact_counts)='object'),
 delivery_may_have_occurred BOOLEAN NOT NULL,
 FOREIGN KEY(tenant_id,subject_id) REFERENCES career_retention_policies(tenant_id,subject_id) ON DELETE CASCADE
);
CREATE INDEX career_retention_event_owner ON career_retention_events(tenant_id,subject_id,deleted_at DESC,id DESC);

CREATE FUNCTION career_retention_preview_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE parent_exists BOOLEAN;
BEGIN
 IF TG_OP='DELETE' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.tenants WHERE id=$1)',TG_TABLE_SCHEMA) INTO parent_exists USING OLD.tenant_id;
  IF parent_exists AND (OLD.consumed_at IS NOT NULL OR OLD.expires_at>clock_timestamp()) THEN RAISE EXCEPTION 'private retention authorization retained'; END IF;
  RETURN OLD;
 END IF;
 IF TG_OP='INSERT' THEN
  IF NEW.consumed_at IS NOT NULL OR NEW.request_key IS NOT NULL OR NEW.applied_revision IS NOT NULL OR NEW.automatic_cascade_consent THEN RAISE EXCEPTION 'private retention preview starts unconsumed'; END IF;
  RETURN NEW;
 END IF;
 IF (to_jsonb(NEW)-ARRAY['consumed_at','request_key','applied_revision','automatic_cascade_consent']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['consumed_at','request_key','applied_revision','automatic_cascade_consent'])
  OR OLD.consumed_at IS NOT NULL OR NEW.consumed_at IS NULL OR NEW.request_key IS NULL OR NEW.applied_revision IS DISTINCT FROM OLD.expected_revision+1
  OR NOT NEW.automatic_cascade_consent OR OLD.expires_at<=clock_timestamp() THEN RAISE EXCEPTION 'private retention preview immutable or expired'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_retention_preview_guard BEFORE INSERT OR UPDATE OR DELETE ON career_retention_previews FOR EACH ROW EXECUTE FUNCTION career_retention_preview_guard();

CREATE FUNCTION career_retention_policy_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE parent_exists BOOLEAN;authorized BOOLEAN;
BEGIN
 IF TG_OP='DELETE' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.tenants WHERE id=$1)',TG_TABLE_SCHEMA) INTO parent_exists USING OLD.tenant_id;
  IF parent_exists THEN RAISE EXCEPTION 'private retention policy history retained'; END IF;
  RETURN OLD;
 END IF;
 IF TG_OP='INSERT' AND NEW.revision<>1 THEN RAISE EXCEPTION 'private retention initial revision invalid'; END IF;
 IF TG_OP='UPDATE' THEN
  IF NEW.tenant_id<>OLD.tenant_id OR NEW.subject_id<>OLD.subject_id OR NEW.scope<>OLD.scope OR NEW.created_at<>OLD.created_at
   OR NEW.deleted_sources<OLD.deleted_sources OR (OLD.last_run_at IS NOT NULL AND (NEW.last_run_at IS NULL OR NEW.last_run_at<OLD.last_run_at)) THEN RAISE EXCEPTION 'private retention identity/progress invalid'; END IF;
  IF NEW.revision=OLD.revision THEN
   IF (to_jsonb(NEW)-ARRAY['deleted_sources','last_run_at','last_safe_code','scan_cursor']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['deleted_sources','last_run_at','last_safe_code','scan_cursor']) THEN RAISE EXCEPTION 'private retention policy revision required'; END IF;
   RETURN NEW;
  END IF;
  IF NEW.revision<>OLD.revision+1 OR NEW.updated_at<OLD.updated_at
   OR NEW.deleted_sources<>OLD.deleted_sources OR NEW.last_run_at IS DISTINCT FROM OLD.last_run_at OR NEW.last_safe_code<>OLD.last_safe_code OR NEW.scan_cursor<>OLD.scan_cursor THEN RAISE EXCEPTION 'private retention policy revision invalid'; END IF;
 END IF;
 IF NEW.enabled THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_retention_previews WHERE tenant_id=$1 AND subject_id=$2 AND scope=$3 AND applied_revision=$4 AND resume_days=$5 AND job_days=$6 AND consumed_at IS NOT NULL AND automatic_cascade_consent)',TG_TABLE_SCHEMA)
   INTO authorized USING NEW.tenant_id,NEW.subject_id,NEW.scope,NEW.revision,NEW.resume_days,NEW.job_days;
  IF authorized IS DISTINCT FROM true THEN RAISE EXCEPTION 'private retention activation requires consumed consent'; END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_retention_policy_guard BEFORE INSERT OR UPDATE OR DELETE ON career_retention_policies FOR EACH ROW EXECUTE FUNCTION career_retention_policy_guard();

CREATE FUNCTION career_retention_event_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='UPDATE' THEN RAISE EXCEPTION 'private retention display event immutable'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_retention_event_guard BEFORE UPDATE ON career_retention_events FOR EACH ROW EXECUTE FUNCTION career_retention_event_guard();
REVOKE ALL ON TABLE career_retention_policies,career_retention_previews,career_retention_events FROM PUBLIC;

-- Nonrolling. Evaluation arms reuse the same answer budget, consent and immutable result states.
LOCK TABLE career_answers,career_evaluation_runs IN ACCESS EXCLUSIVE MODE;
DO $$ DECLARE c record; BEGIN
 FOR c IN SELECT conname FROM pg_constraint WHERE conrelid='career_answers'::regclass AND contype='c'
  AND pg_get_constraintdef(oid) LIKE '%retrieval_mode%' LOOP
  EXECUTE format('ALTER TABLE career_answers DROP CONSTRAINT %I',c.conname);
 END LOOP;
END $$;
ALTER TABLE career_answers ADD CONSTRAINT career_answers_mode_v176 CHECK(
 (retrieval_mode IN('keyword','evaluation') AND retrieval_query_id IS NULL) OR
 (retrieval_mode IN('vector','hybrid') AND retrieval_query_id IS NOT NULL)
);
CREATE TABLE career_evaluation_answer_pairs (
 id UUID PRIMARY KEY, run_id UUID NOT NULL, case_id UUID NOT NULL, tenant_id BIGINT NOT NULL,
 subject_id VARCHAR(512) NOT NULL, model_id VARCHAR(256) NOT NULL,
 model_digest CHAR(64) NOT NULL CHECK(model_digest ~ '^[0-9a-f]{64}$'), created_at TIMESTAMPTZ NOT NULL,
 UNIQUE(id,tenant_id,subject_id),
 FOREIGN KEY(run_id,tenant_id,subject_id) REFERENCES career_evaluation_runs(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(run_id,case_id) REFERENCES career_evaluation_run_cases(run_id,case_id) ON DELETE CASCADE
);
CREATE INDEX career_evaluation_answer_pair_history ON career_evaluation_answer_pairs(tenant_id,subject_id,run_id,case_id,created_at DESC,id DESC);
CREATE TABLE career_evaluation_answer_links (
 pair_id UUID NOT NULL, arm TEXT NOT NULL CHECK(arm IN('native','openviking')),
 answer_id UUID NOT NULL UNIQUE, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 PRIMARY KEY(pair_id,arm),
 FOREIGN KEY(pair_id,tenant_id,subject_id) REFERENCES career_evaluation_answer_pairs(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(answer_id,tenant_id,subject_id) REFERENCES career_answers(id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE TABLE career_evaluation_answer_pair_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE, subject_id VARCHAR(512) NOT NULL,
 request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),
 fingerprint CHAR(64) NOT NULL CHECK(fingerprint ~ '^[0-9a-f]{64}$'),
 pair_id UUID REFERENCES career_evaluation_answer_pairs(id) ON DELETE SET NULL,
 PRIMARY KEY(tenant_id,subject_id,request_key)
);
CREATE FUNCTION career_eval_answer_link_deleted() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 EXECUTE format('DELETE FROM %I.career_answers WHERE id=$1 AND tenant_id=$2 AND subject_id=$3',TG_TABLE_SCHEMA)
 USING OLD.answer_id,OLD.tenant_id,OLD.subject_id;
 RETURN OLD;
END $$;
CREATE TRIGGER career_eval_answer_link_deleted AFTER DELETE ON career_evaluation_answer_links
 FOR EACH ROW EXECUTE FUNCTION career_eval_answer_link_deleted();
CREATE FUNCTION career_eval_answer_pin() RETURNS trigger LANGUAGE plpgsql AS $$ DECLARE valid BOOLEAN; BEGIN
 IF TG_OP='UPDATE' THEN RAISE EXCEPTION 'paired answer link immutable';END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_answers a JOIN %I.career_evaluation_answer_pairs p ON p.id=$1 WHERE a.id=$2 AND a.tenant_id=p.tenant_id AND a.subject_id=p.subject_id AND a.retrieval_mode=''evaluation'' AND a.status IN(''awaiting_consent'',''no_evidence'') AND a.model_id=p.model_id AND a.model_digest=p.model_digest)',TG_TABLE_SCHEMA,TG_TABLE_SCHEMA)
 INTO valid USING NEW.pair_id,NEW.answer_id;
 IF valid IS DISTINCT FROM true THEN RAISE EXCEPTION 'invalid paired answer link';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_eval_answer_pin BEFORE INSERT OR UPDATE ON career_evaluation_answer_links FOR EACH ROW EXECUTE FUNCTION career_eval_answer_pin();
CREATE FUNCTION career_eval_answer_pair_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 RAISE EXCEPTION 'paired answer selection immutable';
END $$;
CREATE TRIGGER career_eval_answer_pair_immutable BEFORE UPDATE ON career_evaluation_answer_pairs FOR EACH ROW EXECUTE FUNCTION career_eval_answer_pair_immutable();
CREATE FUNCTION career_eval_answer_pair_receipt_guard() RETURNS trigger LANGUAGE plpgsql AS $$ DECLARE present BOOLEAN; BEGIN
 IF TG_OP='DELETE' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.tenants WHERE id=$1)',TG_TABLE_SCHEMA) INTO present USING OLD.tenant_id;
  IF present THEN RAISE EXCEPTION 'paired answer receipt retained';END IF;RETURN OLD;
 ELSIF TG_OP='UPDATE' THEN
  IF (NEW.tenant_id,NEW.subject_id,NEW.request_key,NEW.fingerprint) IS DISTINCT FROM
   (OLD.tenant_id,OLD.subject_id,OLD.request_key,OLD.fingerprint) OR NEW.pair_id IS NOT NULL THEN RAISE EXCEPTION 'paired answer receipt immutable';END IF;
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_evaluation_answer_pairs WHERE id=$1)',TG_TABLE_SCHEMA) INTO present USING OLD.pair_id;
  IF present THEN RAISE EXCEPTION 'paired answer receipt retained';END IF;RETURN NEW;
 END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_evaluation_answer_pairs WHERE id=$1 AND tenant_id=$2 AND subject_id=$3)',TG_TABLE_SCHEMA) INTO present USING NEW.pair_id,NEW.tenant_id,NEW.subject_id;
 IF present IS DISTINCT FROM true THEN RAISE EXCEPTION 'paired answer receipt scope invalid';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_eval_answer_pair_receipt_guard BEFORE INSERT OR UPDATE OR DELETE ON career_evaluation_answer_pair_receipts
 FOR EACH ROW EXECUTE FUNCTION career_eval_answer_pair_receipt_guard();
REVOKE ALL ON TABLE career_evaluation_answer_pairs,career_evaluation_answer_links,career_evaluation_answer_pair_receipts FROM PUBLIC;
CREATE OR REPLACE FUNCTION career_answer_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE actual_count INTEGER;valid BOOLEAN;
BEGIN
 IF TG_OP='INSERT' THEN
  IF NEW.status NOT IN('awaiting_consent','no_evidence') THEN RAISE EXCEPTION 'private answer initial state invalid';END IF;RETURN NEW;
 END IF;
 IF (to_jsonb(NEW)-ARRAY['status','error_code','send_consumed_at','deadline_at','completed_at','lease_token','request_key','output_json'])<>(to_jsonb(OLD)-ARRAY['status','error_code','send_consumed_at','deadline_at','completed_at','lease_token','request_key','output_json']) THEN RAISE EXCEPTION 'private answer immutable';END IF;
 IF OLD.status='awaiting_consent' THEN
  IF NEW.status NOT IN('sending','cancelled') THEN RAISE EXCEPTION 'private answer transition invalid';END IF;
  IF NEW.status='sending' THEN
   IF NEW.send_consumed_at>=OLD.expires_at OR NEW.send_consumed_at<OLD.created_at THEN RAISE EXCEPTION 'private answer consent expired';END IF;
   IF NEW.retrieval_mode='evaluation' THEN
    EXECUTE format('SELECT count(*) FROM %I.career_evaluation_answer_links WHERE answer_id=$1 AND tenant_id=$2 AND subject_id=$3',TG_TABLE_SCHEMA) INTO actual_count USING NEW.id,NEW.tenant_id,NEW.subject_id;
    IF actual_count<>1 THEN RAISE EXCEPTION 'paired answer link unavailable';END IF;
    actual_count:=NEW.source_count;
   ELSE
   EXECUTE format('SELECT count(*) FROM %I.career_answer_sources WHERE answer_id=$1',TG_TABLE_SCHEMA) INTO actual_count USING NEW.id;
   END IF;
   EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_answer_receipts WHERE tenant_id=$1 AND subject_id=$2 AND request_key=$3 AND answer_id=$4)',TG_TABLE_SCHEMA) INTO valid USING NEW.tenant_id,NEW.subject_id,NEW.request_key,NEW.id;
   IF actual_count<>NEW.source_count OR valid IS DISTINCT FROM true THEN RAISE EXCEPTION 'private answer consent dependencies changed';END IF;
  END IF;
 ELSIF OLD.status='sending' THEN
  IF NEW.status NOT IN('succeeded','unknown','cancelled') OR NEW.send_consumed_at<>OLD.send_consumed_at OR NEW.deadline_at<>OLD.deadline_at OR NEW.lease_token<>OLD.lease_token OR NEW.request_key<>OLD.request_key THEN RAISE EXCEPTION 'private answer completion invalid';END IF;
 ELSE RAISE EXCEPTION 'private answer terminal';END IF;
 RETURN NEW;
END $$;

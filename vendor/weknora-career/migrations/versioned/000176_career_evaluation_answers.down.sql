LOCK TABLE career_answers,career_evaluation_answer_pairs,career_evaluation_answer_links,career_evaluation_answer_pair_receipts IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_evaluation_answer_pair_receipts) OR EXISTS(SELECT 1 FROM career_evaluation_answer_pairs) OR EXISTS(SELECT 1 FROM career_answers WHERE retrieval_mode='evaluation') THEN
  RAISE EXCEPTION 'paired answer history or receipts block rollback';
 END IF;
END $$;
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
   EXECUTE format('SELECT count(*) FROM %I.career_answer_sources WHERE answer_id=$1',TG_TABLE_SCHEMA) INTO actual_count USING NEW.id;
   EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_answer_receipts WHERE tenant_id=$1 AND subject_id=$2 AND request_key=$3 AND answer_id=$4)',TG_TABLE_SCHEMA) INTO valid USING NEW.tenant_id,NEW.subject_id,NEW.request_key,NEW.id;
   IF actual_count<>NEW.source_count OR valid IS DISTINCT FROM true THEN RAISE EXCEPTION 'private answer consent dependencies changed';END IF;
  END IF;
 ELSIF OLD.status='sending' THEN
  IF NEW.status NOT IN('succeeded','unknown','cancelled') OR NEW.send_consumed_at<>OLD.send_consumed_at OR NEW.deadline_at<>OLD.deadline_at OR NEW.lease_token<>OLD.lease_token OR NEW.request_key<>OLD.request_key THEN RAISE EXCEPTION 'private answer completion invalid';END IF;
 ELSE RAISE EXCEPTION 'private answer terminal';END IF;
 RETURN NEW;
END $$;
DROP TABLE career_evaluation_answer_pair_receipts,career_evaluation_answer_links,career_evaluation_answer_pairs;
DROP FUNCTION career_eval_answer_pair_receipt_guard(),career_eval_answer_pin(),career_eval_answer_link_deleted(),career_eval_answer_pair_immutable();
ALTER TABLE career_answers DROP CONSTRAINT career_answers_mode_v176;
ALTER TABLE career_answers ADD CONSTRAINT career_answers_retrieval_mode_check CHECK(retrieval_mode IN('keyword','vector','hybrid'));
ALTER TABLE career_answers ADD CHECK((retrieval_mode='keyword' AND retrieval_query_id IS NULL) OR(retrieval_mode IN('vector','hybrid') AND retrieval_query_id IS NOT NULL));

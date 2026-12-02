-- Fence concurrent writes before inspecting accounting facts.
LOCK TABLE career_answer_token_usage IN ACCESS EXCLUSIVE MODE NOWAIT;
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM career_answer_token_usage WHERE response_status = 'invalid_output') THEN
  RAISE EXCEPTION 'private usage for invalid responses retained';
 END IF;
END $$;
CREATE OR REPLACE FUNCTION career_answer_token_usage_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE bound BOOLEAN;
BEGIN
 IF TG_OP = 'UPDATE' THEN
  RAISE EXCEPTION 'private answer token usage is immutable';
 ELSIF TG_OP = 'DELETE' THEN
  EXECUTE format('SELECT EXISTS (SELECT 1 FROM %I.career_model_request_reservations WHERE tenant_id=$1 AND subject_id=$2 AND operation=$3 AND run_id=$4)', TG_TABLE_SCHEMA)
    INTO bound USING OLD.tenant_id, OLD.subject_id, OLD.operation, OLD.run_id;
  IF bound THEN RAISE EXCEPTION 'private answer token usage retained'; END IF;
  RETURN OLD;
 END IF;
 EXECUTE format('SELECT EXISTS (SELECT 1 FROM %I.career_answers WHERE id=$1 AND tenant_id=$2 AND subject_id=$3 AND status=''succeeded'')', TG_TABLE_SCHEMA)
   INTO bound USING NEW.run_id, NEW.tenant_id, NEW.subject_id;
 IF NOT bound THEN RAISE EXCEPTION 'private answer token usage requires a saved answer'; END IF;
 RETURN NEW;
END $$;
ALTER TABLE career_answer_token_usage DROP COLUMN response_status;

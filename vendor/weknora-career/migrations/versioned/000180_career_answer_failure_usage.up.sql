ALTER TABLE career_answer_token_usage ADD COLUMN response_status TEXT NOT NULL DEFAULT 'succeeded'
 CHECK (response_status IN ('succeeded', 'invalid_output'));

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
 EXECUTE format('SELECT EXISTS (SELECT 1 FROM %I.career_answers WHERE id=$1 AND tenant_id=$2 AND subject_id=$3 AND send_consumed_at IS NOT NULL AND ((status=''succeeded'' AND $4=''succeeded'') OR (status=''unknown'' AND error_code=''invalid_output'' AND $4=''invalid_output'')))', TG_TABLE_SCHEMA)
   INTO bound USING NEW.run_id, NEW.tenant_id, NEW.subject_id, NEW.response_status;
 IF NOT bound THEN RAISE EXCEPTION 'private answer usage requires its recorded response outcome'; END IF;
 RETURN NEW;
END $$;

CREATE TABLE career_answer_token_usage (
 tenant_id BIGINT NOT NULL,
 subject_id VARCHAR(512) NOT NULL,
 operation TEXT NOT NULL DEFAULT 'answer' CHECK (operation = 'answer'),
 run_id UUID NOT NULL,
 prompt_tokens INTEGER NOT NULL CHECK (prompt_tokens > 0),
 completion_tokens INTEGER NOT NULL CHECK (completion_tokens > 0),
 total_tokens INTEGER NOT NULL CHECK (total_tokens::bigint = prompt_tokens::bigint + completion_tokens),
 PRIMARY KEY (tenant_id, subject_id, operation, run_id),
 FOREIGN KEY (tenant_id, subject_id, operation, run_id)
  REFERENCES career_model_request_reservations (tenant_id, subject_id, operation, run_id) ON DELETE CASCADE
);
REVOKE ALL ON TABLE career_answer_token_usage FROM PUBLIC;

CREATE FUNCTION career_answer_token_usage_guard() RETURNS trigger LANGUAGE plpgsql AS $$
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
CREATE TRIGGER career_answer_token_usage_guard BEFORE INSERT OR UPDATE OR DELETE ON career_answer_token_usage
 FOR EACH ROW EXECUTE FUNCTION career_answer_token_usage_guard();

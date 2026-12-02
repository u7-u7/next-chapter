CREATE TABLE career_answer_rate_quotes (
 answer_id UUID NOT NULL,
 tenant_id BIGINT NOT NULL,
 subject_id VARCHAR(512) NOT NULL,
 currency TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
 prompt_micros_per_million BIGINT NOT NULL CHECK (prompt_micros_per_million BETWEEN 0 AND 1000000000),
 completion_micros_per_million BIGINT NOT NULL CHECK (completion_micros_per_million BETWEEN 0 AND 1000000000),
 PRIMARY KEY (answer_id),
 FOREIGN KEY (answer_id, tenant_id, subject_id) REFERENCES career_answers (id, tenant_id, subject_id) ON DELETE CASCADE
);
REVOKE ALL ON TABLE career_answer_rate_quotes FROM PUBLIC;

CREATE FUNCTION career_answer_rate_quote_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE bound BOOLEAN;
BEGIN
 IF TG_OP = 'UPDATE' THEN RAISE EXCEPTION 'private answer rate quote is immutable'; END IF;
 IF TG_OP = 'DELETE' THEN
  EXECUTE format('SELECT EXISTS (SELECT 1 FROM %I.career_answers WHERE id=$1)', TG_TABLE_SCHEMA)
   INTO bound USING OLD.answer_id;
  IF bound THEN RAISE EXCEPTION 'private answer rate quote retained'; END IF;
  RETURN OLD;
 END IF;
 EXECUTE format('SELECT EXISTS (SELECT 1 FROM %I.career_answers WHERE id=$1 AND tenant_id=$2 AND subject_id=$3 AND status=''awaiting_consent'')', TG_TABLE_SCHEMA)
  INTO bound USING NEW.answer_id, NEW.tenant_id, NEW.subject_id;
 IF NOT bound THEN RAISE EXCEPTION 'private answer rate quote requires an unconsumed preview'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_answer_rate_quote_guard BEFORE INSERT OR UPDATE OR DELETE ON career_answer_rate_quotes
 FOR EACH ROW EXECUTE FUNCTION career_answer_rate_quote_guard();

ALTER TABLE career_answer_token_usage
 ADD COLUMN currency TEXT,
 ADD COLUMN prompt_micros_per_million BIGINT,
 ADD COLUMN completion_micros_per_million BIGINT,
 ADD CONSTRAINT career_answer_cost_rate_tuple CHECK (
  (currency IS NULL AND prompt_micros_per_million IS NULL AND completion_micros_per_million IS NULL)
  OR (currency IS NOT NULL AND currency ~ '^[A-Z]{3}$' AND
   prompt_micros_per_million IS NOT NULL AND prompt_micros_per_million BETWEEN 0 AND 1000000000 AND
   completion_micros_per_million IS NOT NULL AND completion_micros_per_million BETWEEN 0 AND 1000000000)
 );
CREATE FUNCTION career_answer_cost_rate_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE rate_matches BOOLEAN;
BEGIN
 EXECUTE format('SELECT COALESCE((SELECT currency IS NOT DISTINCT FROM $4 AND prompt_micros_per_million IS NOT DISTINCT FROM $5 AND completion_micros_per_million IS NOT DISTINCT FROM $6 FROM %I.career_answer_rate_quotes WHERE answer_id=$1 AND tenant_id=$2 AND subject_id=$3), $4 IS NULL)', TG_TABLE_SCHEMA)
   INTO rate_matches USING NEW.run_id, NEW.tenant_id, NEW.subject_id, NEW.currency, NEW.prompt_micros_per_million, NEW.completion_micros_per_million;
 IF NOT rate_matches THEN RAISE EXCEPTION 'private answer cost rate differs from preview'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_answer_cost_rate_guard BEFORE INSERT ON career_answer_token_usage
 FOR EACH ROW EXECUTE FUNCTION career_answer_cost_rate_guard();

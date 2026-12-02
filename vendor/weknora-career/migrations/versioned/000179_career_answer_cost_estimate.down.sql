-- Fence concurrent writes before inspecting accounting facts.
LOCK TABLE career_answer_token_usage, career_answer_rate_quotes IN ACCESS EXCLUSIVE MODE NOWAIT;
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM career_answer_rate_quotes)
  OR EXISTS (SELECT 1 FROM career_answer_token_usage WHERE currency IS NOT NULL) THEN
  RAISE EXCEPTION 'private answer pricing facts retained';
 END IF;
END $$;
DROP TRIGGER career_answer_cost_rate_guard ON career_answer_token_usage;
DROP FUNCTION career_answer_cost_rate_guard();
ALTER TABLE career_answer_token_usage
 DROP CONSTRAINT career_answer_cost_rate_tuple,
 DROP COLUMN currency, DROP COLUMN prompt_micros_per_million, DROP COLUMN completion_micros_per_million;
DROP TABLE career_answer_rate_quotes;
DROP FUNCTION career_answer_rate_quote_guard();

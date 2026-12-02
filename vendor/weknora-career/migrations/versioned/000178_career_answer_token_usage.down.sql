-- Fence concurrent writes before inspecting accounting facts.
LOCK TABLE career_answer_token_usage IN ACCESS EXCLUSIVE MODE NOWAIT;
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM career_answer_token_usage) THEN
  RAISE EXCEPTION 'private answer token usage retained';
 END IF;
END $$;
DROP TABLE career_answer_token_usage;
DROP FUNCTION career_answer_token_usage_guard();

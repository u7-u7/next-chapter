LOCK TABLE career_interview_generation_slots,career_interview_generation_intents,career_interview_generation_runs,career_interview_generation_outputs,career_interview_generation_receipts IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_interview_generation_slots) OR EXISTS(SELECT 1 FROM career_interview_generation_intents) OR EXISTS(SELECT 1 FROM career_interview_generation_runs) OR EXISTS(SELECT 1 FROM career_interview_generation_outputs) OR EXISTS(SELECT 1 FROM career_interview_generation_receipts) THEN RAISE EXCEPTION 'refuse to discard private interview consent/history/tombstones'; END IF;
END $$;
DROP TRIGGER career_interview_generation_tombstone ON career_interview_sessions;
DROP FUNCTION career_interview_generation_tombstone();
DROP TABLE career_interview_generation_outputs;
DROP FUNCTION career_interview_generation_output_guard();
DROP TABLE career_interview_generation_receipts;
DROP TABLE career_interview_generation_slots;
ALTER TABLE career_interview_generation_intents DROP CONSTRAINT career_interview_intent_run;
DROP TABLE career_interview_generation_runs;
DROP TABLE career_interview_generation_intents;

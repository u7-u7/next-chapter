LOCK TABLE career_interview_sessions,career_interview_messages,career_interview_receipts IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN IF EXISTS(SELECT 1 FROM career_interview_sessions) OR EXISTS(SELECT 1 FROM career_interview_messages) OR EXISTS(SELECT 1 FROM career_interview_receipts) THEN RAISE EXCEPTION 'refuse to discard interviews or replay tombstones'; END IF; END $$;
DROP TABLE career_interview_receipts;
DROP TABLE career_interview_messages;
DROP TABLE career_interview_sessions;
DROP FUNCTION career_interview_session_tombstone();
DROP FUNCTION career_interview_session_guard();
DROP FUNCTION career_interview_message_guard();

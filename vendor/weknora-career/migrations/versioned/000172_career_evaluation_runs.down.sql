-- Never delete private execution or possible-delivery facts to make rollback fit.
LOCK TABLE career_evaluation_runs,career_evaluation_run_cases,career_evaluation_run_receipts,career_model_request_reservations IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_evaluation_runs) OR EXISTS(SELECT 1 FROM career_evaluation_run_cases) OR EXISTS(SELECT 1 FROM career_evaluation_run_receipts) OR EXISTS(SELECT 1 FROM career_model_request_reservations WHERE operation='evaluation_recall') THEN RAISE EXCEPTION 'live evaluation or delivery facts block rollback';END IF;
END $$;
DROP TABLE career_evaluation_run_receipts,career_evaluation_run_cases,career_evaluation_runs;
DROP FUNCTION career_evaluation_run_tombstone(),career_evaluation_run_guard(),career_evaluation_run_case_guard(),career_evaluation_run_roster();
ALTER TABLE career_model_request_reservations DROP CONSTRAINT career_model_request_reservations_operation_check;
ALTER TABLE career_model_request_reservations ADD CONSTRAINT career_model_request_reservations_operation_check CHECK(operation IN('composition','interview','roadmap','embedding','answer','agent','openviking_projection','openviking_recall'));

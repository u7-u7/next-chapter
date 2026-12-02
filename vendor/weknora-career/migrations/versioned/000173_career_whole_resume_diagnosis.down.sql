DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_diagnosis_reports) OR EXISTS(SELECT 1 FROM career_diagnosis_receipts) OR EXISTS(SELECT 1 FROM career_model_request_reservations WHERE operation='diagnosis') THEN RAISE EXCEPTION 'private diagnosis or sending history retained';END IF;
END $$;
DROP TABLE career_diagnosis_receipts,career_diagnosis_review_snapshots,career_diagnosis_intents,career_diagnosis_calls,career_diagnosis_reports;
DROP FUNCTION career_diagnosis_intent_guard(),career_diagnosis_call_guard(),career_diagnosis_report_guard();
ALTER TABLE career_structure_snapshots DROP CONSTRAINT career_structure_snapshot_revision_owner;
ALTER TABLE career_model_request_reservations DROP CONSTRAINT career_model_request_reservations_operation_check;
ALTER TABLE career_model_request_reservations ADD CONSTRAINT career_model_request_reservations_operation_check CHECK(operation IN('composition','interview','roadmap','embedding','answer','agent','openviking_projection','openviking_recall','evaluation_recall'));

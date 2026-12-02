DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_answers) OR EXISTS(SELECT 1 FROM career_answer_receipts) OR EXISTS(SELECT 1 FROM career_model_request_reservations WHERE operation='answer') THEN RAISE EXCEPTION 'private answer records or delivery facts retained';END IF;
END $$;
DROP TRIGGER career_answer_identity_changed ON tenants;
DROP TRIGGER career_answer_identity_changed ON users;
DROP TRIGGER career_answer_identity_changed ON tenant_members;
DROP TABLE career_answer_sources,career_answer_receipts,career_answers;
DROP FUNCTION career_answer_identity_changed(),career_answer_receipt_guard(),career_answer_source_deleted(),career_answer_source_guard(),career_answer_guard();
ALTER TABLE career_model_request_reservations DROP CONSTRAINT career_model_request_reservations_operation_check;
ALTER TABLE career_model_request_reservations ADD CONSTRAINT career_model_request_reservations_operation_check CHECK(operation IN('composition','interview','roadmap','embedding'));

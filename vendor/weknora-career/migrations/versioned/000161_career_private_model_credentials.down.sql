LOCK TABLE career_model_credentials,career_model_request_reservations IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_model_credentials) OR EXISTS(SELECT 1 FROM career_model_request_reservations WHERE credential_revision<>0) THEN RAISE EXCEPTION 'private credentials require explicit migration'; END IF;
END $$;
DROP TRIGGER career_request_credential_guard ON career_model_request_reservations;
DROP FUNCTION career_request_credential_guard();
ALTER TABLE career_model_request_reservations DROP COLUMN credential_revision;
DROP TRIGGER career_credential_guard ON career_model_credentials;
DROP FUNCTION career_credential_guard();
DROP TABLE career_model_credentials;

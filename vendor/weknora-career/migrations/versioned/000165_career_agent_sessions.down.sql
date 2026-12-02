DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_agent_sessions) OR EXISTS(SELECT 1 FROM career_agent_receipts) OR EXISTS(SELECT 1 FROM career_model_request_reservations WHERE operation='agent') THEN RAISE EXCEPTION 'private research content or delivery facts retained';END IF;
END $$;
DROP TRIGGER career_agent_identity_changed ON tenants;
DROP TRIGGER career_agent_identity_changed ON users;
DROP TRIGGER career_agent_identity_changed ON tenant_members;
ALTER TABLE career_agent_sessions DROP CONSTRAINT career_agent_head_owner;
DROP TABLE career_agent_sources,career_agent_receipts,career_agent_steps,career_agent_sessions;
DROP FUNCTION career_agent_session_guard(),career_agent_step_guard(),career_agent_source_guard(),career_agent_source_deleted(),career_agent_receipt_guard(),career_agent_identity_changed();
ALTER TABLE career_model_request_reservations DROP CONSTRAINT career_model_request_reservations_operation_check;
ALTER TABLE career_model_request_reservations ADD CONSTRAINT career_model_request_reservations_operation_check CHECK(operation IN('composition','interview','roadmap','embedding','answer'));

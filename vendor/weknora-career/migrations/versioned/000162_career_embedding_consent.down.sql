DO $$ DECLARE used BOOLEAN; BEGIN
 IF EXISTS(SELECT 1 FROM career_embedding_intents) OR EXISTS(SELECT 1 FROM career_embedding_runs) OR EXISTS(SELECT 1 FROM career_model_request_reservations WHERE operation='embedding') THEN
  RAISE EXCEPTION 'private embedding consent and possible delivery facts retained';
 END IF;
 IF to_regclass('career_private.embedding_vectors') IS NOT NULL THEN
  EXECUTE 'SELECT EXISTS(SELECT 1 FROM career_private.embedding_vectors)' INTO used;
  IF used THEN RAISE EXCEPTION 'private source vectors retained'; END IF;
 END IF;
END $$;
DROP TRIGGER career_embedding_tenant_changed ON tenants;
DROP FUNCTION career_embedding_tenant_changed();
DROP TRIGGER career_embedding_user_changed ON users;
DROP FUNCTION career_embedding_user_changed();
DROP TRIGGER career_embedding_member_changed ON tenant_members;
DROP FUNCTION career_embedding_member_changed();
DROP TABLE IF EXISTS career_private.embedding_vectors;
DROP FUNCTION career_embedding_vector_guard();
DROP TABLE career_embedding_runs;
DROP FUNCTION career_embedding_run_guard();
DROP TABLE career_embedding_intents;
DROP FUNCTION career_embedding_intent_guard();
ALTER TABLE career_model_request_reservations DROP CONSTRAINT career_model_request_reservations_operation_check;
ALTER TABLE career_model_request_reservations ADD CONSTRAINT career_model_request_reservations_operation_check CHECK(operation IN('composition','interview','roadmap'));

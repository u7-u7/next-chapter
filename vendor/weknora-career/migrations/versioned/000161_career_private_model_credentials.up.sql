CREATE TABLE career_model_credentials (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 model_id VARCHAR(256) NOT NULL CHECK(length(model_id)>0),revision BIGINT NOT NULL CHECK(revision>0),
 mode TEXT NOT NULL CHECK(mode IN('personal','deployment','blocked')),encrypted_key BYTEA,
 created_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(tenant_id,subject_id,model_id),
 CONSTRAINT career_credential_cipher_shape CHECK((mode='personal' AND encrypted_key IS NOT NULL AND octet_length(encrypted_key) BETWEEN 30 AND 4125) OR (mode<>'personal' AND encrypted_key IS NULL))
);
CREATE FUNCTION career_credential_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE parent_exists BOOLEAN;
BEGIN
 IF TG_OP='DELETE' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.tenants WHERE id=$1)',TG_TABLE_SCHEMA) INTO parent_exists USING OLD.tenant_id;
  IF parent_exists THEN RAISE EXCEPTION 'private credential revision retained; block instead'; END IF;RETURN OLD;
 END IF;
 IF NEW.tenant_id<>OLD.tenant_id OR NEW.subject_id<>OLD.subject_id OR NEW.model_id<>OLD.model_id OR NEW.created_at<>OLD.created_at OR NEW.revision<>OLD.revision+1 OR NEW.updated_at<OLD.updated_at THEN RAISE EXCEPTION 'private credential revision invalid'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_credential_guard BEFORE UPDATE OR DELETE ON career_model_credentials FOR EACH ROW EXECUTE FUNCTION career_credential_guard();

ALTER TABLE career_model_request_reservations ADD COLUMN credential_revision BIGINT NOT NULL DEFAULT 0 CHECK(credential_revision>=0);
CREATE FUNCTION career_request_credential_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE current_revision BIGINT;current_mode TEXT;
BEGIN
 EXECUTE format('SELECT revision,mode FROM %I.career_model_credentials WHERE tenant_id=$1 AND subject_id=$2 AND model_id=$3 FOR UPDATE',TG_TABLE_SCHEMA)
  INTO current_revision,current_mode USING NEW.tenant_id,NEW.subject_id,NEW.model_id;
 IF current_mode='blocked' OR NEW.credential_revision<>COALESCE(current_revision,0) THEN RAISE EXCEPTION 'private request credential changed'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_request_credential_guard BEFORE INSERT ON career_model_request_reservations FOR EACH ROW EXECUTE FUNCTION career_request_credential_guard();
REVOKE ALL ON TABLE career_model_credentials FROM PUBLIC;

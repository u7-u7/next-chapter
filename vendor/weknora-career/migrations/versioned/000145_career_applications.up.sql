-- Private manual records: no external submission/calendar/model effects.
CREATE TABLE career_applications (
 id UUID PRIMARY KEY, tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 company TEXT NOT NULL CHECK(length(company) BETWEEN 1 AND 200 AND length(btrim(company))>0),
 role TEXT NOT NULL CHECK(length(role) BETWEEN 1 AND 200 AND length(btrim(role))>0),
 city TEXT NOT NULL CHECK(length(city)<=100), notes TEXT NOT NULL CHECK(length(notes)<=4000),
 stage TEXT NOT NULL CHECK(stage IN ('saved','applied','interview','offer','accepted','rejected','withdrawn')),
 applied_at TIMESTAMPTZ, revision BIGINT NOT NULL CHECK(revision>=1),
 created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL,
 UNIQUE(id,tenant_id,subject_id)
);
CREATE INDEX career_applications_owner ON career_applications(tenant_id,subject_id,updated_at DESC,id DESC);
CREATE INDEX career_applications_stage ON career_applications(tenant_id,subject_id,stage,updated_at DESC,id DESC);
CREATE TABLE career_application_items (
 id UUID PRIMARY KEY, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 application_id UUID NOT NULL, kind TEXT NOT NULL CHECK(kind IN('interview','offer','todo')),
 title TEXT NOT NULL CHECK(length(title) BETWEEN 1 AND 200 AND length(btrim(title))>0),
 notes TEXT NOT NULL CHECK(length(notes)<=4000), interview JSONB, offer JSONB, todo JSONB,
 revision BIGINT NOT NULL CHECK(revision>=1), created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL,
 UNIQUE(id,application_id,tenant_id,subject_id), UNIQUE(id,tenant_id,subject_id),
 FOREIGN KEY(application_id,tenant_id,subject_id) REFERENCES career_applications(id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK(((kind='interview' AND jsonb_typeof(interview)='object' AND offer IS NULL AND todo IS NULL AND
   interview->>'status' IN('scheduled','completed','cancelled') AND length(interview->>'location')<=500 AND length(interview->>'timezone') BETWEEN 1 AND 100 AND interview ?& ARRAY['starts_at','ends_at','timezone','location','status']) OR
 (kind='offer' AND jsonb_typeof(offer)='object' AND interview IS NULL AND todo IS NULL AND offer->>'status' IN('pending','accepted','declined','expired') AND length(offer->>'details')<=4000 AND offer ?& ARRAY['details','deadline','status']) OR
 (kind='todo' AND jsonb_typeof(todo)='object' AND interview IS NULL AND offer IS NULL AND todo->>'status' IN('open','done','cancelled') AND todo ?& ARRAY['due_at','status'])) IS TRUE),
 CHECK(COALESCE(octet_length(interview::text),0)+COALESCE(octet_length(offer::text),0)+COALESCE(octet_length(todo::text),0)<=32768)
);
CREATE INDEX career_application_items_owner ON career_application_items(tenant_id,subject_id,application_id,updated_at DESC,id DESC);
CREATE TABLE career_application_events (
 id UUID PRIMARY KEY, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL, application_id UUID NOT NULL,
 item_id UUID, entity TEXT NOT NULL CHECK(entity IN('application','item')), action TEXT NOT NULL CHECK(action IN('created','updated','deleted')),
 kind TEXT NOT NULL CHECK(kind IN('','interview','offer','todo')), revision BIGINT NOT NULL CHECK(revision>=1),
 from_state VARCHAR(20) NOT NULL, to_state VARCHAR(20) NOT NULL, created_at TIMESTAMPTZ NOT NULL,
 FOREIGN KEY(application_id,tenant_id,subject_id) REFERENCES career_applications(id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK((entity='application' AND item_id IS NULL AND kind='') OR (entity='item' AND item_id IS NOT NULL AND kind<>''))
);
CREATE INDEX career_application_events_owner ON career_application_events(tenant_id,subject_id,application_id,created_at,id);
CREATE TABLE career_application_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE, subject_id VARCHAR(512) NOT NULL,
 request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'), fingerprint VARCHAR(64) NOT NULL CHECK(fingerprint='' OR fingerprint ~ '^[0-9a-f]{64}$'),
 operation TEXT NOT NULL CHECK(operation IN('application','item')), application_id UUID, item_id UUID,
 PRIMARY KEY(tenant_id,subject_id,request_key),
 FOREIGN KEY(application_id,tenant_id,subject_id) REFERENCES career_applications(id,tenant_id,subject_id),
 FOREIGN KEY(item_id,application_id,tenant_id,subject_id) REFERENCES career_application_items(id,application_id,tenant_id,subject_id),
 CHECK((fingerprint='' AND application_id IS NULL AND item_id IS NULL) OR
       (fingerprint<>'' AND application_id IS NOT NULL AND ((operation='application' AND item_id IS NULL) OR (operation='item' AND item_id IS NOT NULL))))
);
CREATE INDEX career_application_receipts_app ON career_application_receipts(application_id);
CREATE INDEX career_application_receipts_item ON career_application_receipts(item_id);
CREATE FUNCTION career_application_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_TABLE_NAME='career_applications' THEN
 UPDATE career_application_receipts SET application_id=NULL,item_id=NULL,fingerprint='' WHERE application_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;
 ELSE
 UPDATE career_application_receipts SET application_id=NULL,item_id=NULL,fingerprint='' WHERE item_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;
 END IF;
 RETURN OLD;
END $$;
CREATE TRIGGER career_application_tombstone BEFORE DELETE ON career_applications FOR EACH ROW EXECUTE FUNCTION career_application_tombstone();
CREATE TRIGGER career_application_item_tombstone BEFORE DELETE ON career_application_items FOR EACH ROW EXECUTE FUNCTION career_application_tombstone();
CREATE FUNCTION career_application_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.id<>OLD.id OR NEW.tenant_id<>OLD.tenant_id OR NEW.subject_id<>OLD.subject_id OR NEW.created_at<>OLD.created_at OR NEW.revision<>OLD.revision+1 THEN RAISE EXCEPTION 'application identity and CAS revision are protected'; END IF;
 IF TG_TABLE_NAME='career_application_items' AND ((to_jsonb(NEW)->>'application_id') IS DISTINCT FROM (to_jsonb(OLD)->>'application_id') OR (to_jsonb(NEW)->>'kind') IS DISTINCT FROM (to_jsonb(OLD)->>'kind')) THEN RAISE EXCEPTION 'item parent and kind immutable'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_application_guard BEFORE UPDATE ON career_applications FOR EACH ROW EXECUTE FUNCTION career_application_guard();
CREATE TRIGGER career_application_item_guard BEFORE UPDATE ON career_application_items FOR EACH ROW EXECUTE FUNCTION career_application_guard();
CREATE FUNCTION career_application_event_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'application events immutable'; END $$;
CREATE TRIGGER career_application_event_immutable BEFORE UPDATE ON career_application_events FOR EACH ROW EXECUTE FUNCTION career_application_event_immutable();

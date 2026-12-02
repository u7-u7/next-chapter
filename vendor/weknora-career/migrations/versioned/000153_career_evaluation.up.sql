CREATE TABLE career_evaluation_datasets (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),current_revision BIGINT NOT NULL CHECK(current_revision BETWEEN 1 AND 100),linked BOOLEAN NOT NULL,created_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL,UNIQUE(id,tenant_id,subject_id)
);
CREATE INDEX career_evaluation_owner ON career_evaluation_datasets(tenant_id,subject_id,updated_at DESC,id DESC);
CREATE TABLE career_evaluation_snapshots (
 dataset_id UUID NOT NULL,revision BIGINT NOT NULL CHECK(revision BETWEEN 1 AND 100),tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,content JSONB NOT NULL CHECK(jsonb_typeof(content)='object'),byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 4194304),created_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(dataset_id,revision),UNIQUE(dataset_id,revision,tenant_id,subject_id),FOREIGN KEY(dataset_id,tenant_id,subject_id) REFERENCES career_evaluation_datasets(id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE TABLE career_evaluation_evidence (
 dataset_id UUID NOT NULL,evidence_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,input JSONB NOT NULL CHECK(jsonb_typeof(input)='object'),basis JSONB NOT NULL CHECK(jsonb_typeof(basis)='object'),document_id UUID NOT NULL,version_id UUID NOT NULL,extraction_run_id UUID,parser_version VARCHAR(160),byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 4194304),
 PRIMARY KEY(dataset_id,evidence_id),FOREIGN KEY(dataset_id,tenant_id,subject_id) REFERENCES career_evaluation_datasets(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(version_id,document_id,tenant_id,subject_id) REFERENCES career_document_versions(id,document_id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(extraction_run_id,document_id,version_id,tenant_id,subject_id,parser_version) REFERENCES career_extraction_runs(id,document_id,version_id,tenant_id,subject_id,parser_version) ON DELETE CASCADE,
 FOREIGN KEY(extraction_run_id) REFERENCES career_extraction_outputs(run_id) ON DELETE CASCADE,
 CHECK((extraction_run_id IS NULL AND parser_version IS NULL) OR (extraction_run_id IS NOT NULL AND parser_version IS NOT NULL))
);
CREATE TABLE career_evaluation_observations (
 id UUID PRIMARY KEY,dataset_id UUID NOT NULL,dataset_revision BIGINT NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,content JSONB NOT NULL CHECK(jsonb_typeof(content)='object'),content_hash CHAR(64) NOT NULL CHECK(content_hash ~ '^[0-9a-f]{64}$'),byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 4194304),created_at TIMESTAMPTZ NOT NULL,
 UNIQUE(id,dataset_id,tenant_id,subject_id),FOREIGN KEY(dataset_id,dataset_revision,tenant_id,subject_id) REFERENCES career_evaluation_snapshots(dataset_id,revision,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE TABLE career_evaluation_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL,request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),operation TEXT NOT NULL CHECK(operation IN('create','edit','import','delete','delete_observation')),fingerprint VARCHAR(64) NOT NULL,dataset_id UUID,revision BIGINT,observation_id UUID,deleted BOOLEAN NOT NULL DEFAULT false,
 PRIMARY KEY(tenant_id,subject_id,request_key),FOREIGN KEY(dataset_id,revision,tenant_id,subject_id) REFERENCES career_evaluation_snapshots(dataset_id,revision,tenant_id,subject_id),
 FOREIGN KEY(observation_id,dataset_id,tenant_id,subject_id) REFERENCES career_evaluation_observations(id,dataset_id,tenant_id,subject_id),
 CHECK((dataset_id IS NOT NULL AND revision IS NOT NULL AND fingerprint ~ '^[0-9a-f]{64}$' AND deleted=false AND ((operation IN('create','edit') AND observation_id IS NULL) OR (operation='import' AND observation_id IS NOT NULL))) OR
 (dataset_id IS NULL AND revision IS NULL AND observation_id IS NULL AND ((fingerprint='' AND deleted=false) OR (operation IN('delete','delete_observation') AND deleted=true AND fingerprint ~ '^[0-9a-f]{64}$'))))
);
CREATE INDEX career_evaluation_receipt_dataset ON career_evaluation_receipts(dataset_id);
CREATE INDEX career_evaluation_receipt_observation ON career_evaluation_receipts(observation_id);
CREATE FUNCTION career_evaluation_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 UPDATE career_evaluation_receipts SET dataset_id=NULL,revision=NULL,observation_id=NULL,fingerprint='',deleted=false WHERE dataset_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;RETURN OLD;
END $$;
CREATE TRIGGER career_evaluation_tombstone BEFORE DELETE ON career_evaluation_datasets FOR EACH ROW EXECUTE FUNCTION career_evaluation_tombstone();
CREATE FUNCTION career_evaluation_observation_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 UPDATE career_evaluation_receipts SET dataset_id=NULL,revision=NULL,observation_id=NULL,fingerprint='',deleted=false WHERE observation_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;RETURN OLD;
END $$;
CREATE TRIGGER career_evaluation_observation_tombstone BEFORE DELETE ON career_evaluation_observations FOR EACH ROW EXECUTE FUNCTION career_evaluation_observation_tombstone();
CREATE FUNCTION career_evaluation_dependency_delete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 DELETE FROM career_evaluation_datasets WHERE id=OLD.dataset_id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;RETURN OLD;
END $$;
CREATE TRIGGER career_evaluation_dependency_delete AFTER DELETE ON career_evaluation_evidence FOR EACH ROW EXECUTE FUNCTION career_evaluation_dependency_delete();
CREATE FUNCTION career_evaluation_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'private evaluation history immutable';END $$;
CREATE TRIGGER career_evaluation_snapshot_immutable BEFORE UPDATE ON career_evaluation_snapshots FOR EACH ROW EXECUTE FUNCTION career_evaluation_immutable();
CREATE TRIGGER career_evaluation_evidence_immutable BEFORE UPDATE ON career_evaluation_evidence FOR EACH ROW EXECUTE FUNCTION career_evaluation_immutable();
CREATE TRIGGER career_evaluation_observation_immutable BEFORE UPDATE ON career_evaluation_observations FOR EACH ROW EXECUTE FUNCTION career_evaluation_immutable();
CREATE FUNCTION career_evaluation_revision_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (to_jsonb(NEW)-ARRAY['current_revision','updated_at']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['current_revision','updated_at']) OR NEW.current_revision<>OLD.current_revision+1 THEN RAISE EXCEPTION 'private evaluation revision protected';END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_evaluation_revision_guard BEFORE UPDATE ON career_evaluation_datasets FOR EACH ROW EXECUTE FUNCTION career_evaluation_revision_guard();

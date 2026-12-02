-- A source tombstone is not an index purge acknowledgement. Persist separate
-- proof, then advance the original outbox only through its matching receipt.
LOCK TABLE career_native_purge_intents,career_native_index_corpora,career_native_index_publications IN ACCESS EXCLUSIVE MODE;
ALTER TABLE career_native_purge_intents DROP CONSTRAINT career_native_purge_intents_state_check;
ALTER TABLE career_native_purge_intents ADD CONSTRAINT career_native_purge_intents_state_check CHECK(state IN('pending','never_published','verified_online'));
ALTER TABLE career_native_purge_intents ADD CONSTRAINT career_native_purge_receipt_identity UNIQUE(id,policy_id,target_generation,tombstone_generation,tenant_id,subject_id);
ALTER TABLE career_native_purge_intents ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0 CHECK(attempts>=0);
ALTER TABLE career_native_purge_intents ADD COLUMN error_code TEXT NOT NULL DEFAULT '' CHECK(error_code IN('','cleanup_unavailable'));

CREATE TABLE career_native_index_purge_receipts (
 intent_id UUID PRIMARY KEY,policy_id UUID NOT NULL,target_generation BIGINT NOT NULL,tombstone_generation BIGINT NOT NULL,
 tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 method TEXT NOT NULL CHECK(method IN('never_published','index_rebuilt','corpus_removed')),
 corpus_id UUID,corpus_generation BIGINT,relation_oid OID,index_oid OID,old_filenode OID,new_filenode OID,
 verified_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(intent_id,policy_id,target_generation,tombstone_generation,tenant_id,subject_id)
  REFERENCES career_native_purge_intents(id,policy_id,target_generation,tombstone_generation,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK((method='never_published' AND corpus_id IS NULL AND corpus_generation IS NULL AND relation_oid IS NULL AND index_oid IS NULL AND old_filenode IS NULL AND new_filenode IS NULL) OR
  (method='index_rebuilt' AND corpus_id IS NOT NULL AND corpus_generation IS NOT NULL AND corpus_generation>0 AND relation_oid IS NOT NULL AND relation_oid<>0 AND index_oid IS NOT NULL AND index_oid<>0 AND old_filenode IS NOT NULL AND old_filenode<>0 AND new_filenode IS NOT NULL AND new_filenode<>0 AND old_filenode<>new_filenode) OR
  (method='corpus_removed' AND corpus_id IS NOT NULL AND corpus_generation IS NOT NULL AND corpus_generation>0 AND relation_oid IS NOT NULL AND relation_oid<>0 AND index_oid IS NOT NULL AND index_oid<>0 AND old_filenode IS NULL AND new_filenode IS NULL))
);
CREATE INDEX career_native_purge_receipts_owner ON career_native_index_purge_receipts(tenant_id,subject_id,intent_id);

CREATE FUNCTION career_native_index_purge_receipt_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN; present BOOLEAN;
BEGIN
 IF TG_OP='DELETE' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_native_purge_intents WHERE id=$1)',TG_TABLE_SCHEMA) INTO present USING OLD.intent_id;
  IF present THEN RAISE EXCEPTION 'private index purge receipt retained while intent exists'; END IF;
  RETURN OLD;
 END IF;
 IF TG_OP='UPDATE' THEN RAISE EXCEPTION 'private index purge receipt immutable'; END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %1$I.career_native_purge_intents d JOIN %1$I.career_native_source_policies p ON p.id=d.policy_id WHERE d.id=$1 AND d.policy_id=$2 AND d.tenant_id=$3 AND d.subject_id=$4 AND d.state=''pending'' AND d.target_generation=$5 AND d.tombstone_generation=$6 AND p.status=''tombstoned'' AND p.generation=d.tombstone_generation AND NOT EXISTS(SELECT 1 FROM %1$I.career_native_source_bindings b WHERE b.policy_id=d.policy_id))',TG_TABLE_SCHEMA)
  INTO valid USING NEW.intent_id,NEW.policy_id,NEW.tenant_id,NEW.subject_id,NEW.target_generation,NEW.tombstone_generation;
 IF NOT valid OR EXISTS(SELECT 1 FROM career_private.corpus_chunks WHERE policy_id=NEW.policy_id) OR EXISTS(SELECT 1 FROM career_private.source_chunks WHERE policy_id=NEW.policy_id) THEN
  RAISE EXCEPTION 'private index purge source authority invalid';
 END IF;
 IF NEW.method='never_published' THEN
  EXECUTE format('SELECT NOT EXISTS(SELECT 1 FROM %I.career_native_index_publications WHERE policy_id=$1)',TG_TABLE_SCHEMA) INTO valid USING NEW.policy_id;
 ELSIF NEW.method='index_rebuilt' THEN
  -- Only the registry's AFTER UPDATE trigger may record this proof. Its OLD
  -- file identity is captured here, not invented by an acknowledgement API.
  IF pg_trigger_depth()<2 THEN RAISE EXCEPTION 'private rebuild receipt requires file transition'; END IF;
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %1$I.career_native_index_publications p JOIN %1$I.career_native_index_corpora c ON c.id=p.corpus_id WHERE p.policy_id=$1 AND p.retired_at IS NOT NULL AND c.id=$2 AND c.generation=$3 AND c.tenant_id=$4 AND c.subject_id=$5 AND c.relation_oid=$6 AND c.index_oid=$7 AND c.index_filenode=$8 AND pg_catalog.pg_relation_filenode(c.index_oid)=$8)',TG_TABLE_SCHEMA)
   INTO valid USING NEW.policy_id,NEW.corpus_id,NEW.corpus_generation,NEW.tenant_id,NEW.subject_id,NEW.relation_oid,NEW.index_oid,NEW.new_filenode;
 ELSE
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %1$I.career_native_index_publications p JOIN %1$I.career_native_index_cleanup d ON d.corpus_id=p.corpus_id WHERE p.policy_id=$1 AND p.retired_at IS NOT NULL AND d.corpus_id=$2 AND d.corpus_generation=$3 AND d.relation_oid=$4 AND d.index_oid=$5 AND d.state=''verified_online'' AND NOT EXISTS(SELECT 1 FROM %1$I.career_native_index_corpora WHERE id=d.corpus_id) AND NOT EXISTS(SELECT 1 FROM pg_catalog.pg_class WHERE oid IN(d.relation_oid,d.index_oid)) AND to_regclass(format(''career_private.%%I'',d.relation_name)) IS NULL AND to_regclass(format(''career_private.%%I'',d.index_name)) IS NULL)',TG_TABLE_SCHEMA)
   INTO valid USING NEW.policy_id,NEW.corpus_id,NEW.corpus_generation,NEW.relation_oid,NEW.index_oid;
 END IF;
 IF NOT valid THEN RAISE EXCEPTION 'private index purge online proof invalid'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_native_index_purge_receipt_guard BEFORE INSERT OR UPDATE OR DELETE ON career_native_index_purge_receipts FOR EACH ROW EXECUTE FUNCTION career_native_index_purge_receipt_guard();

CREATE FUNCTION career_native_index_purge_state_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN;
BEGIN
 IF (to_jsonb(NEW)-ARRAY['state','attempts','error_code']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['state','attempts','error_code']) OR OLD.state<>'pending' THEN RAISE EXCEPTION 'private purge intent immutable except verified completion or retry'; END IF;
 IF NEW.state='pending' THEN
  IF NEW.attempts<>OLD.attempts+1 OR NEW.error_code<>'cleanup_unavailable' THEN RAISE EXCEPTION 'private purge retry invalid'; END IF;
  RETURN NEW;
 END IF;
 IF NEW.state NOT IN('never_published','verified_online') OR NEW.attempts<>OLD.attempts OR NEW.error_code<>'' THEN RAISE EXCEPTION 'private purge completion invalid'; END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_native_index_purge_receipts WHERE intent_id=$1 AND ((method=''never_published'' AND $2=''never_published'') OR (method IN(''index_rebuilt'',''corpus_removed'') AND $2=''verified_online'')))',TG_TABLE_SCHEMA)
  INTO valid USING NEW.id,NEW.state;
 IF NOT valid THEN RAISE EXCEPTION 'private purge intent requires matching receipt'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_native_index_purge_state_guard BEFORE UPDATE ON career_native_purge_intents FOR EACH ROW EXECUTE FUNCTION career_native_index_purge_state_guard();

CREATE FUNCTION career_native_index_purge_receipt_completed() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 EXECUTE format('UPDATE %I.career_native_purge_intents SET state=$1,error_code='''' WHERE id=$2 AND state=''pending''',TG_TABLE_SCHEMA)
  USING CASE WHEN NEW.method='never_published' THEN 'never_published' ELSE 'verified_online' END,NEW.intent_id;
 RETURN NEW;
END $$;
CREATE TRIGGER career_native_index_purge_receipt_completed AFTER INSERT ON career_native_index_purge_receipts FOR EACH ROW EXECUTE FUNCTION career_native_index_purge_receipt_completed();

CREATE FUNCTION career_native_index_rebuilt_receipts() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 -- Publication generation changes without an actual new index file never
 -- satisfy a deletion. The 157 BEFORE trigger verifies the new native catalog.
 IF NEW.index_filenode=OLD.index_filenode THEN RETURN NEW; END IF;
 EXECUTE format('INSERT INTO %1$I.career_native_index_purge_receipts(intent_id,policy_id,target_generation,tombstone_generation,tenant_id,subject_id,method,corpus_id,corpus_generation,relation_oid,index_oid,old_filenode,new_filenode)
 SELECT d.id,d.policy_id,d.target_generation,d.tombstone_generation,d.tenant_id,d.subject_id,''index_rebuilt'',$1,$2,$3,$4,$5,$6
 FROM %1$I.career_native_purge_intents d JOIN %1$I.career_native_index_publications p ON p.policy_id=d.policy_id
 WHERE d.state=''pending'' AND p.corpus_id=$1 AND p.retired_at IS NOT NULL AND d.tenant_id=$7 AND d.subject_id=$8',TG_TABLE_SCHEMA)
  USING NEW.id,NEW.generation,NEW.relation_oid,NEW.index_oid,OLD.index_filenode,NEW.index_filenode,NEW.tenant_id,NEW.subject_id;
 RETURN NEW;
END $$;
CREATE TRIGGER career_native_index_rebuilt_receipts AFTER UPDATE OF index_filenode ON career_native_index_corpora FOR EACH ROW EXECUTE FUNCTION career_native_index_rebuilt_receipts();
REVOKE ALL ON TABLE career_native_index_purge_receipts FROM PUBLIC;

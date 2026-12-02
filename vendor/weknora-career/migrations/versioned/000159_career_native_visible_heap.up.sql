-- REINDEX may include recently-dead tuples while an unrelated old snapshot is
-- alive. Existing corpora require a visible-row heap rebuild before retrieval.
LOCK TABLE career_native_index_corpora IN ACCESS EXCLUSIVE MODE;
CREATE TABLE career_native_index_heap_states (
 corpus_id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 relation_filenode OID NOT NULL CHECK(relation_filenode<>0),generation BIGINT NOT NULL CHECK(generation>0),
 needs_rebuild BOOLEAN NOT NULL,verified_at TIMESTAMPTZ,
 attempts INTEGER NOT NULL DEFAULT 0 CHECK(attempts>=0),error_code TEXT NOT NULL DEFAULT '' CHECK(error_code IN('','cleanup_unavailable')),
 FOREIGN KEY(corpus_id,tenant_id,subject_id) REFERENCES career_native_index_corpora(id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK((needs_rebuild AND verified_at IS NULL) OR (NOT needs_rebuild AND verified_at IS NOT NULL))
);
INSERT INTO career_native_index_heap_states(corpus_id,tenant_id,subject_id,relation_filenode,generation,needs_rebuild)
 SELECT id,tenant_id,subject_id,pg_catalog.pg_relation_filenode(relation_oid),generation,true FROM career_native_index_corpora;

CREATE FUNCTION career_native_index_heap_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN;
BEGIN
 IF TG_OP='DELETE' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_native_index_corpora WHERE id=$1)',TG_TABLE_SCHEMA) INTO valid USING OLD.corpus_id;
  IF valid THEN RAISE EXCEPTION 'private heap proof retained while corpus exists'; END IF;RETURN OLD;
 END IF;
 IF TG_OP='UPDATE' THEN
  IF (to_jsonb(NEW)-ARRAY['attempts','error_code']) IS NOT DISTINCT FROM (to_jsonb(OLD)-ARRAY['attempts','error_code']) AND NEW.attempts=OLD.attempts+1 AND NEW.error_code='cleanup_unavailable' THEN RETURN NEW; END IF;
  IF (to_jsonb(NEW)-ARRAY['relation_filenode','generation','needs_rebuild','verified_at','error_code']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['relation_filenode','generation','needs_rebuild','verified_at','error_code']) OR NEW.relation_filenode=OLD.relation_filenode OR NEW.generation<=OLD.generation THEN RAISE EXCEPTION 'private heap transition invalid'; END IF;
 END IF;
 IF pg_trigger_depth()<2 OR NEW.needs_rebuild OR NEW.verified_at IS NULL OR NEW.error_code<>'' THEN RAISE EXCEPTION 'private heap proof requires physical transition'; END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_native_index_corpora WHERE id=$1 AND tenant_id=$2 AND subject_id=$3 AND generation=$4 AND pg_catalog.pg_relation_filenode(relation_oid)=$5)',TG_TABLE_SCHEMA)
  INTO valid USING NEW.corpus_id,NEW.tenant_id,NEW.subject_id,NEW.generation,NEW.relation_filenode;
 IF NOT valid THEN RAISE EXCEPTION 'private heap catalog invalid'; END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_native_index_heap_guard BEFORE INSERT OR UPDATE OR DELETE ON career_native_index_heap_states FOR EACH ROW EXECUTE FUNCTION career_native_index_heap_guard();

CREATE FUNCTION career_native_index_heap_created() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 EXECUTE format('INSERT INTO %I.career_native_index_heap_states(corpus_id,tenant_id,subject_id,relation_filenode,generation,needs_rebuild,verified_at) VALUES($1,$2,$3,$4,$5,false,clock_timestamp())',TG_TABLE_SCHEMA)
  USING NEW.id,NEW.tenant_id,NEW.subject_id,pg_catalog.pg_relation_filenode(NEW.relation_oid),NEW.generation;
 RETURN NEW;
END $$;
CREATE TRIGGER career_native_index_heap_created AFTER INSERT ON career_native_index_corpora FOR EACH ROW EXECUTE FUNCTION career_native_index_heap_created();

CREATE OR REPLACE FUNCTION career_native_index_rebuilt_receipts() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE old_heap OID;new_heap OID;
BEGIN
 IF NEW.index_filenode=OLD.index_filenode THEN RETURN NEW; END IF;
 EXECUTE format('SELECT relation_filenode FROM %I.career_native_index_heap_states WHERE corpus_id=$1 FOR UPDATE',TG_TABLE_SCHEMA) INTO old_heap USING NEW.id;
 new_heap:=pg_catalog.pg_relation_filenode(NEW.relation_oid);
 -- Merely changing the index file does not prove its corpus statistics are
 -- free of deleted tuples. Only a changed heap can acknowledge source purges.
 IF old_heap IS NULL OR new_heap IS NULL OR old_heap=new_heap THEN RETURN NEW; END IF;
 EXECUTE format('UPDATE %I.career_native_index_heap_states SET relation_filenode=$1,generation=$2,needs_rebuild=false,verified_at=clock_timestamp(),error_code='''' WHERE corpus_id=$3',TG_TABLE_SCHEMA)
  USING new_heap,NEW.generation,NEW.id;
 EXECUTE format('INSERT INTO %1$I.career_native_index_purge_receipts(intent_id,policy_id,target_generation,tombstone_generation,tenant_id,subject_id,method,corpus_id,corpus_generation,relation_oid,index_oid,old_filenode,new_filenode)
 SELECT d.id,d.policy_id,d.target_generation,d.tombstone_generation,d.tenant_id,d.subject_id,''index_rebuilt'',$1,$2,$3,$4,$5,$6
 FROM %1$I.career_native_purge_intents d JOIN %1$I.career_native_index_publications p ON p.policy_id=d.policy_id
 WHERE d.state=''pending'' AND p.corpus_id=$1 AND p.retired_at IS NOT NULL AND d.tenant_id=$7 AND d.subject_id=$8',TG_TABLE_SCHEMA)
  USING NEW.id,NEW.generation,NEW.relation_oid,NEW.index_oid,OLD.index_filenode,NEW.index_filenode,NEW.tenant_id,NEW.subject_id;
 RETURN NEW;
END $$;
REVOKE ALL ON TABLE career_native_index_heap_states FROM PUBLIC;

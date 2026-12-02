LOCK TABLE career_native_index_corpora,career_native_index_heap_states IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_native_index_heap_states) THEN RAISE EXCEPTION 'private heap verification requires explicit migration'; END IF;
END $$;
DROP TRIGGER career_native_index_heap_created ON career_native_index_corpora;
DROP TRIGGER career_native_index_heap_guard ON career_native_index_heap_states;
DROP FUNCTION career_native_index_heap_created();
DROP FUNCTION career_native_index_heap_guard();
DROP TABLE career_native_index_heap_states;
CREATE OR REPLACE FUNCTION career_native_index_rebuilt_receipts() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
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

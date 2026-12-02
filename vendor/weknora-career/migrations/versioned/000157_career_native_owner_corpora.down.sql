LOCK TABLE career_native_index_corpora,career_native_index_cleanup,career_native_index_publications,career_private.corpus_chunks IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_native_index_corpora) OR EXISTS(SELECT 1 FROM career_native_index_cleanup) OR EXISTS(SELECT 1 FROM career_native_index_publications) OR EXISTS(SELECT 1 FROM career_private.corpus_chunks) OR
  EXISTS(SELECT 1 FROM pg_inherits WHERE inhparent='career_private.corpus_chunks'::regclass) THEN
  RAISE EXCEPTION 'cannot roll back nonempty private corpus storage or cleanup receipts';
 END IF;
END $$;
DROP TRIGGER career_native_index_tenant_changed ON tenants;
DROP TRIGGER career_native_index_user_changed ON users;
DROP TRIGGER career_native_index_member_changed ON tenant_members;
DROP TRIGGER career_native_index_binding_retire ON career_native_source_bindings;
DROP TRIGGER career_native_index_cleanup_guard ON career_native_index_cleanup;
DROP TRIGGER career_native_index_corpus_deleted ON career_native_index_corpora;
DROP TRIGGER career_native_index_publication_guard ON career_native_index_publications;
DROP TRIGGER career_native_index_corpus_guard ON career_native_index_corpora;
DROP TRIGGER career_native_index_chunk_guard ON career_private.corpus_chunks;
DROP FUNCTION career_native_index_tenant_changed();
DROP FUNCTION career_native_index_user_changed();
DROP FUNCTION career_native_index_member_changed();
DROP FUNCTION career_native_index_binding_retire();
DROP FUNCTION career_native_index_cleanup_guard();
DROP FUNCTION career_native_index_corpus_deleted();
DROP FUNCTION career_native_index_publication_guard();
DROP FUNCTION career_native_index_corpus_guard();
DROP FUNCTION career_native_index_chunk_guard();
DROP TABLE career_native_index_publications;
DROP TABLE career_private.corpus_chunks;
DROP TABLE career_native_index_corpora;
DROP TABLE career_native_index_cleanup;
ALTER TABLE career_native_source_bindings DROP CONSTRAINT career_native_binding_index_provenance;

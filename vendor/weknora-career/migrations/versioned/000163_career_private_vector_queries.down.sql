DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_vector_queries) OR EXISTS(SELECT 1 FROM career_vector_query_sources) THEN RAISE EXCEPTION 'private query text, consent and results retained';END IF;
END $$;
DROP TABLE IF EXISTS career_private.query_vectors;
DROP FUNCTION career_query_vector_guard();
DROP TRIGGER career_vector_query_identity_changed ON tenants;
DROP TRIGGER career_vector_query_identity_changed ON users;
DROP TRIGGER career_vector_query_identity_changed ON tenant_members;
DROP FUNCTION career_vector_query_identity_changed();
DROP TABLE career_vector_query_sources;
DROP FUNCTION career_vector_query_source_deleted();
DROP FUNCTION career_vector_query_source_guard();
DROP TABLE career_vector_queries;
DROP FUNCTION career_vector_query_guard();

-- PostgreSQL char_length must equal Unicode codepoint count, including emoji.
-- SQL_ASCII would count UTF-8 bytes and cannot safely represent span semantics.
DO $$ BEGIN
 IF current_setting('server_encoding') <> 'UTF8' THEN
  RAISE EXCEPTION 'private source chunks require UTF8 database encoding';
 END IF;
END $$;
-- Foundation only: NO extension installation, BM25 index, embedding or publication.
-- Deliberately fail if this namespace already exists: never adopt/overwrite it.
CREATE SCHEMA career_private;
REVOKE ALL ON SCHEMA career_private FROM PUBLIC;
CREATE TABLE career_private.source_chunks (
 id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 tenant_id BIGINT NOT NULL,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 policy_id UUID NOT NULL,
 policy_generation BIGINT NOT NULL CHECK(policy_generation=1),
 source_sha256 CHAR(64) NOT NULL CHECK(source_sha256 ~ '^[0-9a-f]{64}$'),
 text_sha256 CHAR(64) NOT NULL CHECK(text_sha256 ~ '^[0-9a-f]{64}$'),
 span_start BIGINT NOT NULL CHECK(span_start>=0),
 span_end BIGINT NOT NULL CHECK(span_end>span_start AND span_end-span_start<=64000),
 content TEXT NOT NULL CHECK(char_length(content)>0 AND char_length(content)=span_end-span_start),
 chunk_sha256 CHAR(64) NOT NULL CHECK(chunk_sha256 ~ '^[0-9a-f]{64}$'),
 created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
 FOREIGN KEY(policy_id,policy_generation,tenant_id,subject_id)
  REFERENCES career_native_source_bindings(policy_id,generation,tenant_id,subject_id) ON DELETE CASCADE,
 UNIQUE(policy_id,policy_generation,tenant_id,subject_id,span_start,span_end)
);
CREATE INDEX source_chunks_owner_policy ON career_private.source_chunks(tenant_id,subject_id,policy_id,policy_generation);
REVOKE ALL ON TABLE career_private.source_chunks FROM PUBLIC;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA career_private FROM PUBLIC;

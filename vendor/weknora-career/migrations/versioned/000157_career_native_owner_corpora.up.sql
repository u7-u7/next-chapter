-- Storage/lifecycle only. No extension installation, private-text publication,
-- runtime registration or change to the legacy unavailable retrieval gate.
DO $$ BEGIN
 IF current_setting('server_encoding')<>'UTF8' THEN RAISE EXCEPTION 'private corpora require UTF8'; END IF;
END $$;
LOCK TABLE career_private.source_chunks IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_private.source_chunks) THEN
  RAISE EXCEPTION 'legacy private chunks require explicit migration before owner corpora';
 END IF;
END $$;

ALTER TABLE career_native_source_bindings ADD CONSTRAINT career_native_binding_index_provenance
 UNIQUE(policy_id,generation,tenant_id,subject_id,source_sha256,text_sha256);

CREATE TABLE career_native_index_corpora (
 id UUID PRIMARY KEY,
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 owner_key CHAR(64) NOT NULL UNIQUE CHECK(owner_key=encode(sha256(convert_to(tenant_id::text||E'\n'||subject_id,'UTF8')),'hex')),
 generation BIGINT NOT NULL CHECK(generation>0),
 dialect_version TEXT NOT NULL DEFAULT 'pg-search-0.25.11-chinese-lindera-v1' CHECK(dialect_version='pg-search-0.25.11-chinese-lindera-v1'),
 relation_name VARCHAR(63) NOT NULL UNIQUE CHECK(relation_name='source_'||replace(id::text,'-','')),
 index_name VARCHAR(63) NOT NULL UNIQUE CHECK(index_name='search_'||replace(id::text,'-','')),
 relation_oid OID NOT NULL UNIQUE CHECK(relation_oid<>0),
 index_oid OID NOT NULL UNIQUE CHECK(index_oid<>0),
 index_filenode OID NOT NULL CHECK(index_filenode<>0),
 created_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL,
 UNIQUE(tenant_id,subject_id),UNIQUE(id,tenant_id,subject_id)
);

-- No tenant/policy FK: this privacy-minimal task survives those rows' deletion.
-- It retains object identity and an opaque owner hash, never source text/IDs.
CREATE TABLE career_native_index_cleanup (
 corpus_id UUID PRIMARY KEY,
 owner_key CHAR(64) NOT NULL CHECK(owner_key ~ '^[0-9a-f]{64}$'),
 corpus_generation BIGINT NOT NULL CHECK(corpus_generation>0),
 relation_name VARCHAR(63) NOT NULL CHECK(relation_name='source_'||replace(corpus_id::text,'-','')),
 index_name VARCHAR(63) NOT NULL CHECK(index_name='search_'||replace(corpus_id::text,'-','')),
 relation_oid OID NOT NULL CHECK(relation_oid<>0),index_oid OID NOT NULL CHECK(index_oid<>0),
 state TEXT NOT NULL CHECK(state IN('pending','running','verified_online')),
 attempts INTEGER NOT NULL DEFAULT 0 CHECK(attempts>=0),
 lease_token UUID,lease_until TIMESTAMPTZ,
 error_code TEXT NOT NULL DEFAULT '' CHECK(error_code IN('','identity_mismatch','cleanup_unavailable')),
 created_at TIMESTAMPTZ NOT NULL,verified_at TIMESTAMPTZ,
 CHECK((state='pending' AND lease_token IS NULL AND lease_until IS NULL AND verified_at IS NULL) OR
  (state='running' AND lease_token IS NOT NULL AND lease_until IS NOT NULL AND verified_at IS NULL) OR
  (state='verified_online' AND lease_token IS NULL AND lease_until IS NULL AND verified_at IS NOT NULL))
);
CREATE INDEX career_native_cleanup_pending ON career_native_index_cleanup(state,created_at,corpus_id);
CREATE INDEX career_native_cleanup_owner ON career_native_index_cleanup(owner_key,state);

CREATE TABLE career_private.corpus_chunks (
 corpus_id UUID NOT NULL,id BIGINT GENERATED ALWAYS AS IDENTITY,
 tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 policy_id UUID NOT NULL,policy_generation BIGINT NOT NULL CHECK(policy_generation=1),
 -- pg_search 0.25.11 cannot index BPCHAR. Keep exact digest constraints on
 -- TEXT columns so the full source/hash predicate can use the native index.
 source_sha256 TEXT NOT NULL CHECK(source_sha256 ~ '^[0-9a-f]{64}$'),
 text_sha256 TEXT NOT NULL CHECK(text_sha256 ~ '^[0-9a-f]{64}$'),
 span_start BIGINT NOT NULL CHECK(span_start>=0),
 span_end BIGINT NOT NULL CHECK(span_end>span_start AND span_end-span_start<=64000),
 content TEXT NOT NULL CHECK(char_length(content)>0 AND char_length(content)=span_end-span_start),
 chunk_sha256 CHAR(64) NOT NULL CHECK(chunk_sha256=encode(sha256(convert_to(content,'UTF8')),'hex')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY(corpus_id,id),UNIQUE(corpus_id,policy_id,policy_generation,span_start,span_end),
 FOREIGN KEY(corpus_id,tenant_id,subject_id) REFERENCES career_native_index_corpora(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(policy_id,policy_generation,tenant_id,subject_id,source_sha256,text_sha256)
  REFERENCES career_native_source_bindings(policy_id,generation,tenant_id,subject_id,source_sha256,text_sha256) ON DELETE CASCADE
) PARTITION BY LIST(corpus_id);
CREATE INDEX corpus_chunks_policy ON career_private.corpus_chunks(policy_id,policy_generation,tenant_id,subject_id);
CREATE FUNCTION career_native_index_chunk_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 RAISE EXCEPTION 'private original index chunks immutable';
END $$;
CREATE TRIGGER career_native_index_chunk_guard BEFORE UPDATE ON career_private.corpus_chunks FOR EACH ROW EXECUTE FUNCTION career_native_index_chunk_guard();

-- Immutable provenance survives binding/corpus invalidation, until its parent
-- policy/tenant is deleted. retired_at is not an index-purge acknowledgement.
CREATE TABLE career_native_index_publications (
 policy_id UUID PRIMARY KEY,policy_generation BIGINT NOT NULL CHECK(policy_generation=1),
 tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 corpus_id UUID NOT NULL,corpus_generation BIGINT NOT NULL CHECK(corpus_generation>0),
 format_version TEXT NOT NULL DEFAULT 'original-runes-v1' CHECK(format_version='original-runes-v1'),
 source_sha256 CHAR(64) NOT NULL CHECK(source_sha256 ~ '^[0-9a-f]{64}$'),
 text_sha256 CHAR(64) NOT NULL CHECK(text_sha256 ~ '^[0-9a-f]{64}$'),
 chunk_count INTEGER NOT NULL CHECK(chunk_count>=0 AND chunk_count<=50000),
 created_at TIMESTAMPTZ NOT NULL,retired_at TIMESTAMPTZ,
 FOREIGN KEY(policy_id,tenant_id,subject_id) REFERENCES career_native_source_policies(id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE INDEX career_native_publications_owner ON career_native_index_publications(tenant_id,subject_id,corpus_id);

CREATE FUNCTION career_native_index_corpus_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE recycled BOOLEAN; valid BOOLEAN;
BEGIN
 IF TG_OP='INSERT' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_native_index_cleanup WHERE corpus_id=$1)',TG_TABLE_SCHEMA) INTO recycled USING NEW.id;
  IF recycled THEN RAISE EXCEPTION 'retired private corpus identity cannot be reused'; END IF;
 ELSE
  IF (to_jsonb(NEW)-ARRAY['generation','index_filenode','updated_at']) IS DISTINCT FROM
     (to_jsonb(OLD)-ARRAY['generation','index_filenode','updated_at']) OR NEW.generation<>OLD.generation+1 OR NEW.updated_at<OLD.updated_at THEN
   RAISE EXCEPTION 'private corpus identity immutable';
  END IF;
 END IF;
 SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_class t
  JOIN pg_catalog.pg_namespace n ON n.oid=t.relnamespace
  JOIN pg_catalog.pg_inherits h ON h.inhrelid=t.oid
  JOIN pg_catalog.pg_index i ON i.indrelid=t.oid AND i.indexrelid=NEW.index_oid
  JOIN pg_catalog.pg_class x ON x.oid=i.indexrelid
  JOIN pg_catalog.pg_am a ON a.oid=x.relam
  WHERE t.oid=NEW.relation_oid AND t.relname=NEW.relation_name AND n.nspname='career_private'
   AND h.inhparent='career_private.corpus_chunks'::regclass AND t.relispartition
   AND pg_catalog.pg_get_expr(t.relpartbound,t.oid)=format('FOR VALUES IN (%L)',NEW.id::text)
   AND x.relname=NEW.index_name AND x.relnamespace=t.relnamespace AND a.amname='bm25'
   AND EXISTS(SELECT 1 FROM pg_catalog.pg_depend dep JOIN pg_catalog.pg_extension ext ON dep.refclassid='pg_catalog.pg_extension'::regclass AND dep.refobjid=ext.oid WHERE dep.classid='pg_catalog.pg_am'::regclass AND dep.objid=a.oid AND dep.deptype='e' AND ext.extname='pg_search' AND ext.extversion='0.25.11')
   AND i.indisvalid AND i.indisready AND i.indislive AND i.indpred IS NULL
   AND i.indexprs IS NULL AND i.indnkeyatts=8 AND i.indnatts=8
   AND (SELECT array_agg(att.attname::text ORDER BY k.ord) FROM unnest(i.indkey::smallint[]) WITH ORDINALITY AS k(attnum,ord) JOIN pg_catalog.pg_attribute att ON att.attrelid=t.oid AND att.attnum=k.attnum)=ARRAY['id','tenant_id','subject_id','policy_id','policy_generation','source_sha256','text_sha256','content']::text[]
   AND EXISTS(SELECT 1 FROM pg_catalog.pg_options_to_table(x.reloptions) opt WHERE opt.option_name='key_field' AND opt.option_value='id')
   AND EXISTS(SELECT 1 FROM pg_catalog.pg_options_to_table(x.reloptions) opt WHERE opt.option_name='text_fields' AND opt.option_value::jsonb#>>'{content,tokenizer,type}'='chinese_lindera')
   AND pg_catalog.pg_relation_filenode(x.oid)=NEW.index_filenode) INTO valid;
 IF NOT valid THEN RAISE EXCEPTION 'private corpus catalog identity invalid'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_native_index_corpus_guard BEFORE INSERT OR UPDATE ON career_native_index_corpora FOR EACH ROW EXECUTE FUNCTION career_native_index_corpus_guard();

CREATE FUNCTION career_native_index_publication_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE valid BOOLEAN; actual_count BIGINT;
BEGIN
 IF TG_OP='INSERT' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %1$I.career_native_source_policies p JOIN %1$I.career_native_source_bindings b ON b.policy_id=p.id JOIN %1$I.career_native_index_corpora c ON c.id=$1 WHERE p.id=$2 AND p.generation=1 AND p.status=''active'' AND p.tenant_id=$3 AND p.subject_id=$4 AND b.source_sha256=$5 AND b.text_sha256=$6 AND c.tenant_id=p.tenant_id AND c.subject_id=p.subject_id AND c.generation=$7)',TG_TABLE_SCHEMA)
   INTO valid USING NEW.corpus_id,NEW.policy_id,NEW.tenant_id,NEW.subject_id,NEW.source_sha256,NEW.text_sha256,NEW.corpus_generation;
  IF NOT valid OR NEW.retired_at IS NOT NULL THEN RAISE EXCEPTION 'private publication authority invalid'; END IF;
  SELECT count(*) INTO actual_count FROM career_private.corpus_chunks WHERE corpus_id=NEW.corpus_id AND policy_id=NEW.policy_id AND policy_generation=NEW.policy_generation AND tenant_id=NEW.tenant_id AND subject_id=NEW.subject_id AND source_sha256=NEW.source_sha256 AND text_sha256=NEW.text_sha256;
  IF actual_count<>NEW.chunk_count THEN RAISE EXCEPTION 'private publication chunk count mismatch'; END IF;
  RETURN NEW;
 END IF;
 IF TG_OP='DELETE' THEN
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.career_native_source_policies WHERE id=$1)',TG_TABLE_SCHEMA) INTO valid USING OLD.policy_id;
  IF valid THEN RAISE EXCEPTION 'private publication provenance retained while policy exists'; END IF;
  RETURN OLD;
 END IF;
 IF (to_jsonb(NEW)-'retired_at') IS DISTINCT FROM (to_jsonb(OLD)-'retired_at') OR OLD.retired_at IS NOT NULL OR NEW.retired_at IS NULL THEN RAISE EXCEPTION 'private publication immutable'; END IF;
 EXECUTE format('SELECT EXISTS(SELECT 1 FROM %1$I.career_native_source_policies p JOIN %1$I.career_native_index_corpora c ON c.id=$1 WHERE p.id=$2 AND p.generation=1 AND p.status=''active'')',TG_TABLE_SCHEMA) INTO valid USING OLD.corpus_id,OLD.policy_id;
 IF valid THEN RAISE EXCEPTION 'live private publication cannot be retired'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_native_index_publication_guard BEFORE INSERT OR UPDATE OR DELETE ON career_native_index_publications FOR EACH ROW EXECUTE FUNCTION career_native_index_publication_guard();

CREATE FUNCTION career_native_index_corpus_deleted() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 EXECUTE format('INSERT INTO %I.career_native_index_cleanup(corpus_id,owner_key,corpus_generation,relation_name,index_name,relation_oid,index_oid,state,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,''pending'',CURRENT_TIMESTAMP)',TG_TABLE_SCHEMA)
  USING OLD.id,OLD.owner_key,OLD.generation,OLD.relation_name,OLD.index_name,OLD.relation_oid,OLD.index_oid;
 EXECUTE format('UPDATE %I.career_native_index_publications SET retired_at=CURRENT_TIMESTAMP WHERE corpus_id=$1 AND retired_at IS NULL',TG_TABLE_SCHEMA) USING OLD.id;
 RETURN OLD;
END $$;
CREATE TRIGGER career_native_index_corpus_deleted AFTER DELETE ON career_native_index_corpora FOR EACH ROW EXECUTE FUNCTION career_native_index_corpus_deleted();

CREATE FUNCTION career_native_index_binding_retire() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 EXECUTE format('UPDATE %I.career_native_index_publications SET retired_at=CURRENT_TIMESTAMP WHERE policy_id=$1 AND retired_at IS NULL',TG_TABLE_SCHEMA) USING OLD.policy_id;
 RETURN OLD;
END $$;
CREATE TRIGGER career_native_index_binding_retire BEFORE DELETE ON career_native_source_bindings FOR EACH ROW EXECUTE FUNCTION career_native_index_binding_retire();

CREATE FUNCTION career_native_index_cleanup_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'private physical cleanup receipt retained'; END IF;
 IF (to_jsonb(NEW)-ARRAY['state','attempts','lease_token','lease_until','error_code','verified_at']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['state','attempts','lease_token','lease_until','error_code','verified_at']) OR OLD.state='verified_online' THEN RAISE EXCEPTION 'private cleanup identity immutable'; END IF;
 IF NEW.state='running' THEN
  IF NOT(NEW.attempts=OLD.attempts+1 AND NEW.lease_token IS DISTINCT FROM OLD.lease_token AND NEW.lease_until>clock_timestamp() AND NEW.lease_until<=clock_timestamp()+interval '5 minutes' AND
    (OLD.state='pending' OR (OLD.state='running' AND OLD.lease_until<clock_timestamp()))) THEN RAISE EXCEPTION 'private cleanup lease invalid'; END IF;
 ELSIF NEW.state='pending' THEN
  IF OLD.state<>'running' OR NEW.attempts<>OLD.attempts THEN RAISE EXCEPTION 'private cleanup retry invalid'; END IF;
 ELSE
  IF OLD.state<>'running' OR OLD.lease_until<=clock_timestamp() OR NEW.attempts<>OLD.attempts THEN RAISE EXCEPTION 'private cleanup completion lease invalid'; END IF;
  IF EXISTS(SELECT 1 FROM pg_catalog.pg_class WHERE oid IN(OLD.relation_oid,OLD.index_oid)) OR
    to_regclass(format('career_private.%I',OLD.relation_name)) IS NOT NULL OR to_regclass(format('career_private.%I',OLD.index_name)) IS NOT NULL THEN RAISE EXCEPTION 'private physical relations still exist'; END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_native_index_cleanup_guard BEFORE UPDATE OR DELETE ON career_native_index_cleanup FOR EACH ROW EXECUTE FUNCTION career_native_index_cleanup_guard();

-- Losing a principal/member/tenant snapshot removes online material immediately;
-- the noncascading task then removes and verifies its native physical relations.
CREATE FUNCTION career_native_index_member_changed() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' OR (NEW.id,NEW.user_id,NEW.tenant_id,NEW.updated_at,NEW.status) IS DISTINCT FROM (OLD.id,OLD.user_id,OLD.tenant_id,OLD.updated_at,OLD.status) THEN
  EXECUTE format('DELETE FROM %I.career_native_index_corpora WHERE tenant_id=$1 AND subject_id=$2',TG_TABLE_SCHEMA) USING OLD.tenant_id,'web_user:'||OLD.user_id;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_native_index_member_changed AFTER UPDATE OR DELETE ON tenant_members FOR EACH ROW EXECUTE FUNCTION career_native_index_member_changed();
CREATE FUNCTION career_native_index_user_changed() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' OR (NEW.id,NEW.updated_at,NEW.is_active,NEW.deleted_at) IS DISTINCT FROM (OLD.id,OLD.updated_at,OLD.is_active,OLD.deleted_at) THEN
  EXECUTE format('DELETE FROM %I.career_native_index_corpora WHERE subject_id=$1',TG_TABLE_SCHEMA) USING 'web_user:'||OLD.id;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_native_index_user_changed AFTER UPDATE OR DELETE ON users FOR EACH ROW EXECUTE FUNCTION career_native_index_user_changed();
CREATE FUNCTION career_native_index_tenant_changed() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.id IS DISTINCT FROM OLD.id OR NEW.status IS DISTINCT FROM 'active' OR NEW.deleted_at IS NOT NULL THEN
  EXECUTE format('DELETE FROM %I.career_native_index_corpora WHERE tenant_id=$1',TG_TABLE_SCHEMA) USING OLD.id;
 END IF;RETURN NEW;
END $$;
CREATE TRIGGER career_native_index_tenant_changed AFTER UPDATE ON tenants FOR EACH ROW EXECUTE FUNCTION career_native_index_tenant_changed();

REVOKE ALL ON TABLE career_native_index_corpora,career_native_index_cleanup,career_native_index_publications,career_private.corpus_chunks FROM PUBLIC;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA career_private FROM PUBLIC;

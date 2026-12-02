-- Nonrolling: stop old API/workers before this migration. No model enablement.
LOCK TABLE career_documents,career_match_reports,career_roadmaps,career_memories,career_interview_sessions,career_interview_generation_intents,career_interview_generation_runs IN ACCESS EXCLUSIVE MODE;
ALTER TABLE career_interview_generation_intents ADD COLUMN context_erased_at TIMESTAMPTZ, ADD COLUMN context_protocol TEXT NOT NULL DEFAULT '' CHECK(context_protocol IN ('','career-interview-memory-context/v1'));
ALTER TABLE career_interview_generation_runs ADD COLUMN context_erased_at TIMESTAMPTZ, ADD COLUMN context_protocol TEXT NOT NULL DEFAULT '' CHECK(context_protocol IN ('','career-interview-memory-context/v1'));
ALTER TABLE career_interview_generation_intents ADD CONSTRAINT career_interview_intents_context_shape CHECK((context_erased_at IS NULL AND model_digest <> '0000000000000000000000000000000000000000000000000000000000000000' AND protocol_digest <> '0000000000000000000000000000000000000000000000000000000000000000' AND payload_digest <> '0000000000000000000000000000000000000000000000000000000000000000') OR (context_erased_at IS NOT NULL AND model_id='' AND model_digest='0000000000000000000000000000000000000000000000000000000000000000' AND protocol_digest='0000000000000000000000000000000000000000000000000000000000000000' AND payload_digest='0000000000000000000000000000000000000000000000000000000000000000' AND provider='' AND model_name='' AND destination=''));
ALTER TABLE career_interview_generation_runs ADD CONSTRAINT career_interview_runs_context_shape CHECK((context_erased_at IS NULL AND model_digest <> '0000000000000000000000000000000000000000000000000000000000000000' AND protocol_digest <> '0000000000000000000000000000000000000000000000000000000000000000' AND payload_digest <> '0000000000000000000000000000000000000000000000000000000000000000') OR (context_erased_at IS NOT NULL AND model_id='' AND model_digest='0000000000000000000000000000000000000000000000000000000000000000' AND protocol_digest='0000000000000000000000000000000000000000000000000000000000000000' AND payload_digest='0000000000000000000000000000000000000000000000000000000000000000' AND status IN('cancelled','unknown') AND lease_token='' AND finished_at IS NOT NULL AND error_code='context_deleted'));
CREATE FUNCTION career_interview_erased_irreversible() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF OLD.context_protocol<>'' AND NEW.context_protocol<>OLD.context_protocol THEN RAISE EXCEPTION 'context protocol immutable'; END IF;
 IF OLD.context_erased_at IS NOT NULL AND to_jsonb(NEW) IS DISTINCT FROM to_jsonb(OLD) THEN RAISE EXCEPTION 'erased interview ledger immutable'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_interview_intent_erased_guard BEFORE UPDATE ON career_interview_generation_intents FOR EACH ROW EXECUTE FUNCTION career_interview_erased_irreversible();
CREATE TRIGGER career_interview_run_erased_guard BEFORE UPDATE ON career_interview_generation_runs FOR EACH ROW EXECUTE FUNCTION career_interview_erased_irreversible();
CREATE TABLE career_interview_intent_disclosures (
 intent_id UUID PRIMARY KEY, session_id UUID NOT NULL, tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 content JSONB NOT NULL CHECK(jsonb_typeof(content)='object'),byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 1048576),created_at TIMESTAMPTZ NOT NULL,
 FOREIGN KEY(intent_id,session_id,tenant_id,subject_id) REFERENCES career_interview_generation_intents(id,session_id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE TABLE career_interview_intent_memory_links (
 intent_id UUID NOT NULL,session_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 memory_id UUID NOT NULL,memory_revision BIGINT NOT NULL,selected BOOLEAN NOT NULL,
 PRIMARY KEY(intent_id,memory_id,memory_revision),
 FOREIGN KEY(intent_id,session_id,tenant_id,subject_id) REFERENCES career_interview_generation_intents(id,session_id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(memory_id,memory_revision,tenant_id,subject_id) REFERENCES career_memory_snapshots(memory_id,revision,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE INDEX career_interview_intent_memory_source ON career_interview_intent_memory_links(memory_id,tenant_id,subject_id);
CREATE TABLE career_interview_run_memory_links (
 run_id UUID NOT NULL,session_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,
 memory_id UUID NOT NULL,memory_revision BIGINT NOT NULL,selected BOOLEAN NOT NULL,
 PRIMARY KEY(run_id,memory_id,memory_revision),
 FOREIGN KEY(run_id,session_id,tenant_id,subject_id) REFERENCES career_interview_generation_runs(id,session_id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(memory_id,memory_revision,tenant_id,subject_id) REFERENCES career_memory_snapshots(memory_id,revision,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE INDEX career_interview_run_memory_source ON career_interview_run_memory_links(memory_id,tenant_id,subject_id);
CREATE TABLE career_interview_session_memory_links (
 session_id UUID NOT NULL,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,memory_id UUID NOT NULL,memory_revision BIGINT NOT NULL,run_id UUID NOT NULL,message_id UUID,created_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(session_id,memory_id,memory_revision,run_id),
 FOREIGN KEY(session_id,tenant_id,subject_id) REFERENCES career_interview_sessions(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(memory_id,memory_revision,tenant_id,subject_id) REFERENCES career_memory_snapshots(memory_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(run_id,session_id,tenant_id,subject_id) REFERENCES career_interview_generation_runs(id,session_id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(message_id,session_id,tenant_id,subject_id) REFERENCES career_interview_messages(id,session_id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE INDEX career_interview_session_memory_source ON career_interview_session_memory_links(memory_id,tenant_id,subject_id);
CREATE FUNCTION career_memory_context_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'memory context immutable'; END $$;
CREATE TRIGGER career_interview_intent_disclosures_immutable BEFORE UPDATE ON career_interview_intent_disclosures FOR EACH ROW EXECUTE FUNCTION career_memory_context_immutable();
CREATE TRIGGER career_interview_intent_memory_links_immutable BEFORE UPDATE ON career_interview_intent_memory_links FOR EACH ROW EXECUTE FUNCTION career_memory_context_immutable();
CREATE TRIGGER career_interview_run_memory_links_immutable BEFORE UPDATE ON career_interview_run_memory_links FOR EACH ROW EXECUTE FUNCTION career_memory_context_immutable();
CREATE TRIGGER career_interview_session_memory_links_immutable BEFORE UPDATE ON career_interview_session_memory_links FOR EACH ROW EXECUTE FUNCTION career_memory_context_immutable();
-- Scrub before snapshot FKs remove the identifying source links. Published
-- sessions cascade as entire aggregates. Go ingress gates consent BEFORE delete.
CREATE FUNCTION career_memory_context_delete() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE ids UUID[];
BEGIN
 SELECT array_agg(DISTINCT session_id) INTO ids FROM career_interview_session_memory_links WHERE memory_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;
 -- Delete published dependent sessions first (the graph forbids cycles).
 DELETE FROM career_interview_sessions WHERE id=ANY(COALESCE(ids,ARRAY[]::uuid[])) AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;
 UPDATE career_interview_generation_slots s SET unresolved_delivery=true WHERE tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id AND EXISTS
 (SELECT 1 FROM career_interview_run_memory_links l JOIN career_interview_generation_runs r ON r.id=l.run_id WHERE l.memory_id=OLD.id AND l.tenant_id=OLD.tenant_id AND l.subject_id=OLD.subject_id AND r.session_id=s.session_id AND r.send_consumed_at IS NOT NULL);
 UPDATE career_interview_generation_runs r SET context_erased_at=clock_timestamp(),model_id='',model_digest='0000000000000000000000000000000000000000000000000000000000000000',protocol_digest='0000000000000000000000000000000000000000000000000000000000000000',payload_digest='0000000000000000000000000000000000000000000000000000000000000000',status=CASE WHEN send_consumed_at IS NOT NULL THEN 'unknown' ELSE 'cancelled' END,error_code='context_deleted',lease_token='',finished_at=COALESCE(finished_at,clock_timestamp())
 WHERE r.tenant_id=OLD.tenant_id AND r.subject_id=OLD.subject_id AND r.context_erased_at IS NULL AND EXISTS(SELECT 1 FROM career_interview_run_memory_links l WHERE l.memory_id=OLD.id AND l.run_id=r.id AND l.tenant_id=OLD.tenant_id AND l.subject_id=OLD.subject_id);
 UPDATE career_interview_generation_intents i SET context_erased_at=clock_timestamp(),model_id='',provider='',model_name='',destination='',model_digest='0000000000000000000000000000000000000000000000000000000000000000',protocol_digest='0000000000000000000000000000000000000000000000000000000000000000',payload_digest='0000000000000000000000000000000000000000000000000000000000000000'
 WHERE i.tenant_id=OLD.tenant_id AND i.subject_id=OLD.subject_id AND i.context_erased_at IS NULL AND EXISTS(SELECT 1 FROM career_interview_intent_memory_links l WHERE l.memory_id=OLD.id AND l.intent_id=i.id AND l.tenant_id=OLD.tenant_id AND l.subject_id=OLD.subject_id);
 DELETE FROM career_interview_intent_disclosures d WHERE d.tenant_id=OLD.tenant_id AND d.subject_id=OLD.subject_id AND EXISTS(SELECT 1 FROM career_interview_generation_intents i WHERE i.id=d.intent_id AND i.context_erased_at IS NOT NULL);
 -- Erasing one dependency erases ALL refs of that frozen input, not only one pin.
 DELETE FROM career_interview_run_memory_links l WHERE l.tenant_id=OLD.tenant_id AND l.subject_id=OLD.subject_id AND EXISTS(SELECT 1 FROM career_interview_generation_runs r WHERE r.id=l.run_id AND r.context_erased_at IS NOT NULL);
 DELETE FROM career_interview_intent_memory_links l WHERE l.tenant_id=OLD.tenant_id AND l.subject_id=OLD.subject_id AND EXISTS(SELECT 1 FROM career_interview_generation_intents i WHERE i.id=l.intent_id AND i.context_erased_at IS NOT NULL);
 RETURN OLD;
END $$;
CREATE TRIGGER career_memory_context_delete BEFORE DELETE ON career_memories FOR EACH ROW EXECUTE FUNCTION career_memory_context_delete();
CREATE TABLE career_deletion_previews (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL,content JSONB NOT NULL,byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 1048576),created_at TIMESTAMPTZ NOT NULL,expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX career_deletion_previews_owner ON career_deletion_previews(tenant_id,subject_id,expires_at);
CREATE TABLE career_deletion_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL,request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),fingerprint CHAR(64) NOT NULL CHECK(fingerprint ~ '^[0-9a-f]{64}$'),PRIMARY KEY(tenant_id,subject_id,request_key)
);
-- Dependency view: roots only, exact owner joins, historical source union.
CREATE VIEW career_memory_context_edges AS
SELECT r.tenant_id,r.subject_id,'match'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_match_reports r JOIN career_structure_sets s ON s.id=r.resume_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'match'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_match_reports r JOIN career_structure_sets s ON s.id=r.job_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'interview'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_interview_sessions r JOIN career_structure_sets s ON s.id=r.resume_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'interview'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_interview_sessions r JOIN career_structure_sets s ON s.id=r.job_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'roadmap'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_roadmaps r JOIN career_structure_sets s ON s.id=r.resume_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'roadmap'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_roadmaps r JOIN career_structure_sets s ON s.id=r.job_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'composition'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_compositions r JOIN career_structure_sets s ON s.id=r.resume_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT r.tenant_id,r.subject_id,'composition'::text child_kind,r.id child_id,s.document_kind::text parent_kind,s.document_id parent_id,false published FROM career_compositions r JOIN career_structure_sets s ON s.id=r.job_structure_id AND s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id
UNION
SELECT tenant_id,subject_id,'roadmap',roadmap_id,'match',report_id,false FROM career_roadmap_source_links WHERE report_id IS NOT NULL
UNION
SELECT tenant_id,subject_id,'roadmap',roadmap_id,'interview',session_id,false FROM career_roadmap_source_links WHERE session_id IS NOT NULL
UNION
SELECT tenant_id,subject_id,'memory',memory_id,'match',report_id,false FROM career_memory_source_links WHERE report_id IS NOT NULL
UNION
SELECT tenant_id,subject_id,'memory',memory_id,'interview',session_id,false FROM career_memory_source_links WHERE session_id IS NOT NULL
UNION
SELECT tenant_id,subject_id,'memory',memory_id,'roadmap',roadmap_id,false FROM career_memory_source_links WHERE roadmap_id IS NOT NULL
UNION
SELECT tenant_id,subject_id,'interview',session_id,'memory',memory_id,true FROM career_interview_session_memory_links
UNION
SELECT e.tenant_id,e.subject_id,'evaluation',e.dataset_id,d.kind::text,e.document_id,false FROM career_evaluation_evidence e JOIN career_documents d ON d.id=e.document_id AND d.tenant_id=e.tenant_id AND d.subject_id=e.subject_id;

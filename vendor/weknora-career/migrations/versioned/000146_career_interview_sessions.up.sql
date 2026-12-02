-- Private pinned interview storage. No generated-question HTTP ingress.
CREATE TABLE career_interview_sessions (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 mode TEXT NOT NULL CHECK(mode IN('tech','project','behavior','hr')),revision BIGINT NOT NULL CHECK(revision BETWEEN 1 AND 42),
 status TEXT NOT NULL CHECK(status IN('draft','active','ended','cancelled')),
 basis JSONB NOT NULL CHECK(jsonb_typeof(basis)='object'),
 resume_structure_id UUID NOT NULL,resume_revision INTEGER NOT NULL,
 job_structure_id UUID NOT NULL,job_revision INTEGER NOT NULL,
 next_sequence INTEGER NOT NULL CHECK(next_sequence BETWEEN 1 AND 41),
 created_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL,ended_at TIMESTAMPTZ,
 UNIQUE(id,tenant_id,subject_id),
 FOREIGN KEY(resume_structure_id,resume_revision,tenant_id,subject_id) REFERENCES career_structure_snapshots(set_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(job_structure_id,job_revision,tenant_id,subject_id) REFERENCES career_structure_snapshots(set_id,revision,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(resume_structure_id,tenant_id,subject_id) REFERENCES career_structure_sets(id,tenant_id,subject_id) ON DELETE CASCADE,
 FOREIGN KEY(job_structure_id,tenant_id,subject_id) REFERENCES career_structure_sets(id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK(resume_structure_id<>job_structure_id),
 CHECK((basis#>>'{resume,structure_id}'=resume_structure_id::text AND basis#>>'{job,structure_id}'=job_structure_id::text AND
 (basis#>>'{resume,revision}')::integer=resume_revision AND (basis#>>'{job,revision}')::integer=job_revision AND
 basis#>>'{resume,source,document_kind}'='resume' AND basis#>>'{job,source,document_kind}'='job') IS TRUE),
 CHECK((status='draft' AND next_sequence=1 AND ended_at IS NULL) OR (status='active' AND next_sequence>=2 AND ended_at IS NULL) OR
 (status='ended' AND next_sequence>=3 AND mod(next_sequence,2)=1 AND ended_at IS NOT NULL) OR (status='cancelled' AND ended_at IS NOT NULL))
);
CREATE INDEX career_interview_sessions_owner ON career_interview_sessions(tenant_id,subject_id,created_at DESC,id DESC);
CREATE TABLE career_interview_messages (
 id UUID PRIMARY KEY,tenant_id BIGINT NOT NULL,subject_id VARCHAR(512) NOT NULL,session_id UUID NOT NULL,
 sequence INTEGER NOT NULL CHECK(sequence BETWEEN 1 AND 40),role TEXT NOT NULL,kind TEXT NOT NULL,text TEXT NOT NULL,created_at TIMESTAMPTZ NOT NULL,
 UNIQUE(session_id,sequence),UNIQUE(id,session_id,tenant_id,subject_id),
 FOREIGN KEY(session_id,tenant_id,subject_id) REFERENCES career_interview_sessions(id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK((mod(sequence,2)=1 AND role='assistant' AND kind='question' AND length(text) BETWEEN 1 AND 2000 AND length(btrim(text))>0) OR
 (mod(sequence,2)=0 AND role='user' AND ((kind='answer' AND length(text) BETWEEN 1 AND 8000 AND length(btrim(text))>0) OR (kind='skipped' AND text=''))))
);
CREATE INDEX career_interview_messages_owner ON career_interview_messages(tenant_id,subject_id,session_id,sequence);
CREATE TABLE career_interview_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,subject_id VARCHAR(512) NOT NULL,
 request_key CHAR(64) NOT NULL CHECK(request_key ~ '^[0-9a-f]{64}$'),operation TEXT NOT NULL CHECK(operation IN('create','answer')),
 fingerprint VARCHAR(64) NOT NULL CHECK(fingerprint='' OR fingerprint ~ '^[0-9a-f]{64}$'),session_id UUID,message_id UUID,
 PRIMARY KEY(tenant_id,subject_id,request_key),
 FOREIGN KEY(session_id,tenant_id,subject_id) REFERENCES career_interview_sessions(id,tenant_id,subject_id),
 FOREIGN KEY(message_id,session_id,tenant_id,subject_id) REFERENCES career_interview_messages(id,session_id,tenant_id,subject_id),
 CHECK((fingerprint='' AND session_id IS NULL AND message_id IS NULL) OR (fingerprint<>'' AND session_id IS NOT NULL AND
 ((operation='create' AND message_id IS NULL) OR (operation='answer' AND message_id IS NOT NULL))))
);
CREATE INDEX career_interview_receipts_session ON career_interview_receipts(session_id);
CREATE FUNCTION career_interview_session_tombstone() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 UPDATE career_interview_receipts SET fingerprint='',session_id=NULL,message_id=NULL WHERE session_id=OLD.id AND tenant_id=OLD.tenant_id AND subject_id=OLD.subject_id;
 RETURN OLD;
END $$;
CREATE TRIGGER career_interview_session_tombstone BEFORE DELETE ON career_interview_sessions FOR EACH ROW EXECUTE FUNCTION career_interview_session_tombstone();
CREATE FUNCTION career_interview_session_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (to_jsonb(NEW)-ARRAY['revision','status','next_sequence','updated_at','ended_at']) IS DISTINCT FROM (to_jsonb(OLD)-ARRAY['revision','status','next_sequence','updated_at','ended_at']) OR NEW.revision<>OLD.revision+1 THEN RAISE EXCEPTION 'interview pins and revision protected'; END IF;
 IF NOT ((OLD.status='draft' AND NEW.status='active' AND NEW.next_sequence=2) OR
 (OLD.status='active' AND NEW.status='active' AND NEW.next_sequence=OLD.next_sequence+1) OR
 (OLD.status='active' AND NEW.status='ended' AND NEW.next_sequence=OLD.next_sequence) OR
 (OLD.status IN('draft','active') AND NEW.status='cancelled' AND NEW.next_sequence=OLD.next_sequence)) THEN RAISE EXCEPTION 'invalid interview transition'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER career_interview_session_guard BEFORE UPDATE ON career_interview_sessions FOR EACH ROW EXECUTE FUNCTION career_interview_session_guard();
CREATE FUNCTION career_interview_message_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'interview messages immutable'; END $$;
CREATE TRIGGER career_interview_message_guard BEFORE UPDATE ON career_interview_messages FOR EACH ROW EXECUTE FUNCTION career_interview_message_guard();

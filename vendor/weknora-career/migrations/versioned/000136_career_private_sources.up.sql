CREATE TABLE career_source_quotas (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 PRIMARY KEY(tenant_id,subject_id)
);
-- Private Career staging is intentionally NOT referenced by native KB/knowledge/index tables.
CREATE TABLE career_documents (
 id UUID PRIMARY KEY,
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK (left(subject_id,9)='web_user:' AND length(subject_id)>9),
 kind VARCHAR(10) NOT NULL CHECK (kind IN ('resume','job')),
 title VARCHAR(120) NOT NULL CHECK (length(btrim(title))>0),
 company VARCHAR(120) NOT NULL DEFAULT '', location VARCHAR(120) NOT NULL DEFAULT '',
 revision BIGINT NOT NULL CHECK (revision>0), current_version_id UUID NOT NULL,
 version_count INTEGER NOT NULL CHECK (version_count BETWEEN 1 AND 50),
 created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL,
 UNIQUE (id,tenant_id,subject_id)
);
CREATE INDEX career_documents_owner ON career_documents(tenant_id,subject_id,kind,created_at DESC,id DESC);
CREATE TABLE career_document_versions (
 id UUID PRIMARY KEY, document_id UUID NOT NULL,
 tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 version_number INTEGER NOT NULL CHECK(version_number BETWEEN 1 AND 50),
 title VARCHAR(120) NOT NULL, company VARCHAR(120) NOT NULL DEFAULT '', location VARCHAR(120) NOT NULL DEFAULT '',
 source_kind VARCHAR(10) NOT NULL CHECK(source_kind IN ('file','manual')),
 file_name VARCHAR(180) NOT NULL, media_type VARCHAR(100) NOT NULL,
 byte_size BIGINT NOT NULL CHECK(byte_size BETWEEN 1 AND 10485760),
 sha256 CHAR(64) NOT NULL CHECK(sha256 ~ '^[0-9a-f]{64}$'),
 extraction_status VARCHAR(20) NOT NULL CHECK(extraction_status IN ('not_started','provided')),
 parser_id TEXT, extracted_text TEXT CHECK(octet_length(extracted_text)<=80000), error_code TEXT,
 created_at TIMESTAMPTZ NOT NULL,
 UNIQUE(document_id,version_number), UNIQUE(id,document_id,tenant_id,subject_id),
 FOREIGN KEY(document_id,tenant_id,subject_id) REFERENCES career_documents(id,tenant_id,subject_id) ON DELETE CASCADE,
 CHECK ((source_kind='file' AND extraction_status='not_started' AND extracted_text IS NULL) OR
        (source_kind='manual' AND extraction_status='provided' AND extracted_text IS NOT NULL))
);
CREATE TABLE career_source_blobs (
 version_id UUID PRIMARY KEY, document_id UUID NOT NULL, tenant_id BIGINT NOT NULL, subject_id VARCHAR(512) NOT NULL,
 content BYTEA NOT NULL CHECK(octet_length(content) BETWEEN 1 AND 10485760),
 FOREIGN KEY(version_id,document_id,tenant_id,subject_id) REFERENCES career_document_versions(id,document_id,tenant_id,subject_id) ON DELETE CASCADE
);
CREATE INDEX career_source_blobs_document ON career_source_blobs(document_id);
CREATE TABLE career_document_receipts (
 tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 subject_id VARCHAR(512) NOT NULL CHECK(left(subject_id,9)='web_user:' AND length(subject_id)>9),
 request_key CHAR(64) NOT NULL, fingerprint VARCHAR(64) NOT NULL,
 document_id UUID, version_id UUID, deleted BOOLEAN NOT NULL DEFAULT false, created_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(tenant_id,subject_id,request_key)
);
-- Receipts intentionally have no document FK: deleted-source replay must return404, not recreate bytes.

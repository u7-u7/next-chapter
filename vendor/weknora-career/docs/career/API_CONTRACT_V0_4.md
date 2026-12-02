> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Career API v0.4 — evidence-bound structured review (next implementation)

Frozen continuation contract2026-10-29; **not implemented merely by this document**. Retains every original PRD module. This step adds useful deterministic candidate grouping and user review, not a substitute for future ResumeAgent/JDAgent or a claim of validated AI extraction accuracy. No paid models or native-private-KB indexing.

## Meaning and immutable basis

Resume basis requires an owned immutable PDF/DOCX version and a succeeded private extraction run for that exact version/hash. JD basis uses its owned immutable user-provided text; company/title metadata is not evidence that a job is official. Server derives all hashes, parser/rule identifiers and source locations. Clients may select source/run IDs but cannot supply authority, trusted provenance or quotes.

```ts
type Basis = {
  document_id: string; version_id: string; document_kind: 'resume'|'job';
  source_sha256: string; text_sha256: string;
  source_provenance: 'extracted_resume'|'provided_job_text';
  extraction_run_id: string|null; parser_version: string|null;
  schema_version: 'career-structure-v1'; ruleset_version: 'literal-sections-v1';
}
type EvidenceInput = {start: number; end: number} // Unicode code points, [start,end)
type Evidence = EvidenceInput & {
  quote: string; quote_sha256: string; locators: SourceLocator[];
  coverage: 'full'|'partial'|'unknown';
}
type ClaimInput = {
  id: string; group_id: string;
  kind: 'education'|'experience'|'project'|'skill'|'jd_requirement'|'unclassified';
  field: 'statement'|'institution'|'degree'|'major'|'organization'|'role'|'name'|'description'|'skill_name'|'requirement';
  value: string; status: 'proposed'|'confirmed'|'rejected';
  evidence: EvidenceInput[];
}
type Claim = Omit<ClaimInput,'evidence'> & {
  origin: 'source_literal'|'manual'; evidence: Evidence[];
  evidence_use: 'support'|'context'|'none'; rule_id: string|null;
}
type Structure = {
  id: string; basis: Basis; revision: number; created_at: string; updated_at: string;
  claims: Claim[]; diagnostics: {code: string; claim_id: string|null; message: string}[];
}
```

`source_literal` means only one evidence range exactly equals `value`; it proves the text occurs in the source, **not that the qualification is true**, the classification is accurate, or the employer is verified. Unbacked additions, nonliteral rewrites or multi-range concatenations are `manual`, with evidence only contextual. A user may select a new exact source slice and obtain source_literal with no automatic rule attribution; origin describes textual support, not who typed or generated it. No normalize/trim/NFC operation is allowed while validating anchors or computing SHA256 of original UTF-8 text and exact rune slices. New-source versions never inherit old evidence automatically. Missing native locations remain unknown/partial; DOCX pages are never invented.

Coverage uses the union of actual source-block intersections with the requested range; no intersection is unknown, incomplete or native-partial mapping is partial, and full requires complete mapped coverage. It is not proof of semantic citation accuracy. Exact quotes/hashes must not use cleaned/merged locator Quote fields. JD text locators are original text lines/paragraphs, not pretend PDF pages.

All candidates start proposed. User may edit, add, confirm or reject each claim; the save request explicitly carries those decisions. UI resets an edited confirmed item to proposed until deliberately reconfirmed. Future matching may use confirmed claims only, and must retain manual-vs-source provenance. Confirmation is not independent fact verification.

## Routes

Native envelope, strict bounded JSON, personal scope/current-member gates and private/no-store/log protections remain unchanged.

| Method | Route | Input / response |
|---|---|---|
| POST | `/resumes/:id/versions/:version_id/structures` | `{extraction_run_id, idempotency_key}` → Structure201 |
| POST | `/jobs/:id/versions/:version_id/structures` | `{idempotency_key}` → Structure201 |
| GET | either source route above | `limit=20&offset=0` → summary rows + total200 |
| GET | `/structures/:id` | optional positive `revision` → current/historical Structure200 |
| PUT | `/structures/:id` | `{expected_revision, claims: ClaimInput[]}` → new immutable revision200 |
| GET | `/structures/:id/revisions` | bounded paging → `{revision,created_at,claim_count,confirmed_count}` rows +total200 |

Claim/group IDs are canonical UUIDs; new user-created IDs are scoped to this set, never native/global references. Reject duplicate IDs, unknown fields/enums, invalid Unicode/ranges and over-limit payloads. Server ignores no client authority: provenance/hash/quote/locator/rule fields are not accepted by write schemas. Existing claim rule IDs survive unchanged source-literal claims; edited/manual/new claims lose automatic-rule attribution.

Rule attribution survives only if old id, group_id, kind, field, value and evidence ranges are all unchanged; reclassification must not retain an unrelated rule's explanation.

Allowed fields by kind: education=`statement,institution,degree,major,description`; experience=`statement,organization,role,description`; project=`statement,name,organization,role,description`; skill=`statement,skill_name,description`; jd_requirement=`statement,requirement,description`; unclassified=`statement,description`. Claims sharing a group_id must share kind; grouping is still user/rule organization, not independently verified relational fact.

An explicit generate/regenerate creates a new candidate set with revision1. It does not overwrite or automatically select an old confirmed set. Same scoped intent returns the same original set at its **current revision** without regeneration (not a byte-identical replay of revision1); the original generated snapshot remains available through `GET ?revision=1`. Conflicting intent409, deleted-source replay cannot resurrect content. Updating an old revision gives409 without clobbering the draft. Source-not-found and cross-owner requests are indistinguishable404; revoked admission403; missing storage503. No synthetic-success fallback.

## Local candidate rules and diagnostics

Use explicit Chinese/English section headings, bullets and explicit field labels only. Keep educational/experience/project entries as literal statements when finer fields are not explicit. Skills do not infer proficiency/years. JD clauses retain negation and alternatives ("Java or Python" stays one clause), and do not infer required/preferred weighting. No rule match yields unclassified source lines, not guessed qualifications. Rule IDs explain grouping, never numerical confidence.

Diagnostics are deterministic review aids: missing recognized section, remaining proposed/unclassified entries, and manual statements needing user verification. Missing evidence points to the immutable basis and does not manufacture a quote for something absent. They are not an employability score or complete resume diagnosis.

## Persistence and bounds

Use next PostgreSQL migration000138. Store a set with immutable basis/current revision, append-only revision snapshots, and minimal per-owner intent tombstones. Composite source/run FKs must prove same document/version/tenant/subject/parser (not two independent unscoped foreign keys). Source/run deletion cascades associated sets/snapshots; no upsert or stale response may recreate them. Every repository read/write rechecks existing active user/tenant/member, and uses the same owner serialization boundary as source deletion and extraction. CAS is transactional; history reads remain private.

Bound each set to200 claims, each value/quote to4000 Unicode code points, at most5 evidence ranges per claim,50 revisions per set,20 sets per source version,1MiB serialized snapshot and100MiB retained structured snapshots per owner. PUT uses a strict1MiB request-body limit (not the existing64KiB small-form helper); individual maxima remain subject to aggregate limits. Exceeding limits is explicit422/413, not silently omitted evidence or success. Do not auto-delete confirmed history to make room. Original/extraction quotas remain separate and documented.

## Required tests and implementation ownership

Rules/evidence: Chinese/emoji/CRLF, repeated text, negated/alternative JD requirements, no native location, malformed/forged ranges and text hashes, manual changes downgrading support, no guessed facts. Repository: real PostgreSQL migrations/CAS/idempotency/tombstones/deletion races/limits, cross-user same tenant, cross-tenant, revoked member and stale extraction run. Service/HTTP: strict bodies, safe errors and native PDF/DOCX → extraction → structure → confirm/read-history persistence. UI: loading/empty/error, draft protection, confirm/reject/edit, regenerating without overwriting accepted work, CAS recovery, scope/navigation invalidation and untrusted-text rendering.

Ownership after the extraction baseline is finalized: parser role owns pure `internal/infrastructure/careerstructure/**` plus initial typed DTOs; backend owns service/repository/handler/interfaces, migration000138 and native route/container wiring; frontend owns Career structure views/API/types/routes/tests; independent ACL role reviews all paths. Integrator owns contracts/docs, final regression and handoff. No competing edits to the current extraction baseline during its acceptance run.

#!/usr/bin/env python3
"""Verified, offline owner-index recovery on a disposable logical-restore target.

Default is a full rollback rehearsal. --commit explicitly persists the same
validated transaction. This is not a live application/admin endpoint, a busy
workflow recovery system, or a grant to adopt objects by name during retrieval.
"""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import uuid

import career_backup_verify as backup
from career_recovery_sql import Session, Journal, trusted_schema

PROTOCOL = "career-owner-index-recovery/v2"
PHYSICAL = {
    "public.career_native_index_corpora": ["relation_oid", "index_oid", "index_filenode", "generation", "updated_at"],
    "public.career_native_index_heap_states": ["relation_filenode", "generation", "needs_rebuild", "verified_at", "attempts", "error_code"],
}
COLUMNS = "corpus_id,id,tenant_id,subject_id,policy_id,policy_generation,source_sha256,text_sha256,span_start,span_end,content,chunk_sha256,created_at"
QUIET_SQL = """SELECT json_build_object(
 'model_permissions',(SELECT count(*) FROM career_preferences WHERE allow_model_transmission),
 'composition_runs',(SELECT count(*) FROM career_composition_generations WHERE status IN('queued','running')),
 'interview_runs',(SELECT count(*) FROM career_interview_generation_runs WHERE status IN('queued','running')),
 'roadmap_runs',(SELECT count(*) FROM career_roadmap_generations WHERE status='running'),
 'extraction_runs',(SELECT count(*) FROM career_extraction_runs WHERE status IN('queued','running')),
 'composition_intents',(SELECT count(*) FROM career_composition_generation_intents WHERE consumed_at IS NULL AND expires_at>clock_timestamp()),
 'interview_intents',(SELECT count(*) FROM career_interview_generation_intents WHERE consumed_at IS NULL AND expires_at>clock_timestamp()),
 'roadmap_intents',(SELECT count(*) FROM career_roadmap_generations WHERE status='awaiting_consent' AND expires_at>clock_timestamp()),
 'pending_purges',(SELECT count(*) FROM career_native_purge_intents WHERE state='pending'),
 'pending_cleanup',(SELECT count(*) FROM career_native_index_cleanup WHERE state<>'verified_online'))"""
PEERS_SQL = """SELECT json_build_object('peers',count(*)) FROM pg_stat_activity
 WHERE datname=current_database() AND pid<>pg_backend_pid() AND backend_type='client backend'"""
CATALOG_SQL = """SELECT COALESCE(json_agg(json_build_object('id',c.id,'relation',c.relation_name,
 'index',c.index_name,'generation',c.generation,'stored_relation_oid',c.relation_oid,
 'stored_index_oid',c.index_oid,'stored_index_file',c.index_filenode,
 'relation_oid',r.oid,'index_oid',i.oid,'heap_file',pg_relation_filenode(r.oid),
 'index_file',pg_relation_filenode(i.oid)) ORDER BY c.id),'[]'::json)
 FROM career_native_index_corpora c
 LEFT JOIN pg_namespace n ON n.nspname='career_private'
 LEFT JOIN pg_class r ON r.relnamespace=n.oid AND r.relname=c.relation_name
 LEFT JOIN pg_class i ON i.relnamespace=n.oid AND i.relname=c.index_name"""
HEAP_SQL = """SELECT json_build_object('corpora',count(*),'ready',count(*) FILTER(
 WHERE NOT h.needs_rebuild AND h.verified_at IS NOT NULL AND h.generation=c.generation
 AND h.relation_filenode=pg_relation_filenode(c.relation_oid)))
 FROM career_native_index_corpora c LEFT JOIN career_native_index_heap_states h ON h.corpus_id=c.id"""


def quiet_sql(version):
    # Older trusted 161 archives have no embedding tables. A 162+ recovery must
    # also fence consumed, possibly delivered requests and live source previews.
    if type(version) is not int or not backup.MIN_MIGRATION <= version <= backup.MAX_MIGRATION:
        raise ValueError("Unsupported quiet-state migration version")
    if version < 162:
        return QUIET_SQL
    sql = QUIET_SQL[:-1] + ", 'embedding_runs',(SELECT count(*) FROM career_embedding_runs WHERE status='sending')," \
        " 'embedding_intents',(SELECT count(*) FROM career_embedding_intents WHERE consumed_at IS NULL AND expires_at>clock_timestamp()))"
    if version >= 163:
        sql = sql[:-1] + ", 'vector_queries',(SELECT count(*) FROM career_vector_queries WHERE status='sending' OR (status='awaiting_consent' AND expires_at>clock_timestamp())))"
    if version >= 164:
        sql = sql[:-1] + ", 'answers',(SELECT count(*) FROM career_answers WHERE status='sending' OR (status='awaiting_consent' AND expires_at>clock_timestamp())))"
    if version >= 165:
        sql = sql[:-1] + ", 'agent_sessions',(SELECT count(*) FROM career_agent_sessions WHERE status IN ('sending','tool_pending'))," \
            " 'agent_steps',(SELECT count(*) FROM career_agent_steps WHERE status IN ('sending','tool_pending') OR (status='awaiting_consent' AND expires_at>clock_timestamp())))"
    if version >= 166:
        sql = sql[:-1] + ", 'projection_intents',(SELECT count(*) FROM career_memory_projection_intents WHERE consumed_at IS NULL AND expires_at>clock_timestamp())," \
            " 'projection_unsettled',(SELECT count(*) FROM career_memory_projections WHERE (retired_at IS NULL AND send_started_at IS NULL) OR (send_started_at IS NOT NULL AND acknowledged_at IS NULL AND cleanup_state<>'verified') OR lease_until>clock_timestamp())," \
            " 'projection_cleanup',(SELECT count(*) FROM career_memory_projections WHERE retired_at IS NOT NULL AND cleanup_state<>'verified'))"
    if version >= 167:
        sql = sql[:-1] + ", 'memory_recalls',(SELECT count(*) FROM career_memory_recalls WHERE status='sending' OR (status='awaiting_consent' AND expires_at>clock_timestamp())))"
    # 170 rewrite and 175 optional reasons use the same composition tables;
    # the base predicates intentionally do not filter out operation='rewrite'.
    if version >= 172:
        sql = sql[:-1] + ", 'evaluation_runs',(SELECT count(*) FROM career_evaluation_runs WHERE status IN ('queued','running') OR (status='awaiting_consent' AND expires_at>clock_timestamp()))," \
            " 'evaluation_cases',(SELECT count(*) FROM career_evaluation_run_cases WHERE status='sending'))"
    if version >= 173:
        sql = sql[:-1] + ", 'diagnosis_calls',(SELECT count(*) FROM career_diagnosis_calls WHERE status IN('queued','leased','sending'))," \
            " 'diagnosis_intents',(SELECT count(*) FROM career_diagnosis_intents WHERE consumed_at IS NULL AND expires_at>clock_timestamp()))"
    if version >= 174:
        # An enabled standing deletion policy or live confirmation is not an
        # authorization to resume automatic erasure on an offline restore.
        sql = sql[:-1] + ", 'retention_policies',(SELECT count(*) FROM career_retention_policies WHERE enabled)," \
            " 'retention_previews',(SELECT count(*) FROM career_retention_previews WHERE consumed_at IS NULL AND expires_at>clock_timestamp()))"
    return sql


def qualified(table):
    if not re.fullmatch(r"(?:public|career_private)\.[a-z][a-z0-9_]*", table):
        raise ValueError("Unexpected restore relation identifier")
    return ".".join(backup.identifier(part) for part in table.split("."))


def projection_copy(table):
    columns = PHYSICAL[table]
    # Columns are fixed program constants, not manifest/caller-provided SQL.
    expression = "to_jsonb(t)-ARRAY[" + ",".join("'" + c + "'" for c in columns) + "]"
    return "COPY (SELECT " + expression + " FROM " + qualified(table) + \
        ' t ORDER BY (' + expression + ')::text COLLATE "C") TO STDOUT'


def load_backup(directory, expected, expected_manifest):
    directory, manifest, archive = backup.load_backup(directory, expected, expected_manifest)
    for name in (*manifest["tables"], *manifest["sequences"]):
        qualified(name)
    if not set(PHYSICAL) <= set(manifest["tables"]):
        raise ValueError("Owner index provenance is missing from the backup")
    return directory, manifest, archive


def assert_offline(session):
    if session.scalar_json(PEERS_SQL)["peers"]:
        raise ValueError("Stop every application/client connected to the restore database")


def require_quiet(quiet):
    if not quiet or any(type(value) is not int or value < 0 for value in quiet.values()) or any(quiet.values()):
        raise ValueError("Busy workflows, live consents, enabled model sends or cleanup require a separate recovery boundary")


def validate_source(session, manifest, schema):
    if session.execute("SELECT system_identifier FROM pg_control_system()").decode().strip() == manifest["source_cluster"]:
        raise ValueError("The source cluster cannot be a recovery target")
    actual = session.execute(backup.TABLES_SQL).decode().splitlines()
    if set(actual) != set(manifest["tables"]):
        raise ValueError("Restored table set does not match the trusted backup")
    # Lock the exact verified objects before checking content or changing DDL.
    session.execute("LOCK TABLE " + ",".join(qualified(t) for t in sorted(actual)) + " IN ACCESS EXCLUSIVE MODE")
    assert_offline(session)
    if session.scalar_json("SELECT json_build_object('version',version,'dirty',dirty) FROM schema_migrations") != manifest["migration"]:
        raise ValueError("Restored migration state changed")
    extensions = session.scalar_json("SELECT jsonb_object_agg(e.extname,jsonb_build_object('version',e.extversion,'schema',n.nspname)) FROM pg_extension e JOIN pg_namespace n ON n.oid=e.extnamespace")
    if extensions != manifest["extensions"] or session.fingerprint(backup.ACL_SQL) != manifest["acl"]:
        raise ValueError("Restored extension or effective permission state changed")
    if session.fingerprint(backup.SCHEMA_SQL) != schema:
        raise ValueError("Restored guard/schema definitions changed")
    for table, expected in manifest["tables"].items():
        if session.fingerprint(backup.table_copy(table)) != expected:
            raise ValueError("Restored data changed after the trusted snapshot")
    if backup.sequence_states(session) != manifest["sequences"]:
        raise ValueError("Restored sequence state changed")
    quiet = session.scalar_json(quiet_sql(manifest["migration"]["version"]))
    require_quiet(quiet)
    return quiet


def rebind_and_rebuild(session):
    before = session.scalar_json(CATALOG_SQL)
    if not before:
        return [], []  # An empty, fully verified private library needs no DDL.
    for corpus in before:
        value = uuid.UUID(corpus["id"])
        if str(value) != corpus["id"] or corpus["relation"] != "source_" + value.hex or \
                corpus["index"] != "search_" + value.hex or not all(corpus.get(k) for k in ("relation_oid", "index_oid", "heap_file", "index_file")):
            raise ValueError("Restored physical object identity is incomplete")
    # This administrative transaction is possible only after every backup/data/
    # permission/guard check above. Ordinary application guards are not relaxed.
    session.execute("""ALTER TABLE career_native_index_corpora DISABLE TRIGGER career_native_index_corpus_guard;
 ALTER TABLE career_native_index_corpora DISABLE TRIGGER career_native_index_rebuilt_receipts;
 ALTER TABLE career_native_index_heap_states DISABLE TRIGGER career_native_index_heap_guard;
 UPDATE career_native_index_corpora c SET relation_oid=r.oid,index_oid=i.oid,index_filenode=pg_relation_filenode(i.oid)
 FROM pg_namespace n,pg_class r,pg_class i WHERE n.nspname='career_private'
 AND r.relnamespace=n.oid AND i.relnamespace=n.oid AND r.relname=c.relation_name AND i.relname=c.index_name;
 UPDATE career_native_index_heap_states h SET relation_filenode=pg_relation_filenode(c.relation_oid),needs_rebuild=true,verified_at=NULL
 FROM career_native_index_corpora c WHERE c.id=h.corpus_id;
 ALTER TABLE career_native_index_corpora ENABLE TRIGGER career_native_index_corpus_guard;
 ALTER TABLE career_native_index_corpora ENABLE TRIGGER career_native_index_rebuilt_receipts;
 ALTER TABLE career_native_index_heap_states ENABLE TRIGGER career_native_index_heap_guard;
 SAVEPOINT catalog_validation;
 UPDATE career_native_index_corpora SET generation=generation+1,updated_at=GREATEST(updated_at,clock_timestamp());
 ROLLBACK TO SAVEPOINT catalog_validation; RELEASE SAVEPOINT catalog_validation""")
    # Use the original guard and physical visible-heap protocol for every owner.
    # The identity/permissions were rebound above, not replaced by a name-only
    # read fallback. No retired receipt, consent or source version is rewritten.
    session.execute("""DO $$ DECLARE c RECORD; original_count BIGINT; kept_count BIGINT; inserted BIGINT; BEGIN
 FOR c IN SELECT * FROM career_native_index_corpora ORDER BY id LOOP
  EXECUTE format('CREATE TEMP TABLE career_restore_keep ON COMMIT DROP AS SELECT """ + COLUMNS + """ FROM career_private.%I WHERE corpus_id=$1 AND tenant_id=$2 AND subject_id=$3',c.relation_name) USING c.id,c.tenant_id,c.subject_id;
  EXECUTE format('SELECT count(*) FROM career_private.%I',c.relation_name) INTO original_count;
  SELECT count(*) INTO kept_count FROM career_restore_keep;
  IF original_count<>kept_count THEN RAISE EXCEPTION 'private restore owner mismatch'; END IF;
  EXECUTE format('TRUNCATE ONLY career_private.%I CONTINUE IDENTITY RESTRICT',c.relation_name);
  EXECUTE format('INSERT INTO career_private.%I(""" + COLUMNS + """) OVERRIDING SYSTEM VALUE SELECT """ + COLUMNS + """ FROM career_restore_keep',c.relation_name);
  GET DIAGNOSTICS inserted=ROW_COUNT;
  IF inserted<>kept_count THEN RAISE EXCEPTION 'private restore row count mismatch'; END IF;
  DROP TABLE career_restore_keep;
  EXECUTE format('REINDEX INDEX career_private.%I',c.index_name);
  IF pg_relation_filenode(c.index_oid)=c.index_filenode THEN RAISE EXCEPTION 'private restore index file unchanged'; END IF;
  UPDATE career_native_index_corpora SET generation=generation+1,index_filenode=pg_relation_filenode(c.index_oid),updated_at=GREATEST(updated_at,clock_timestamp()) WHERE id=c.id;
 END LOOP; END $$""")
    after = session.scalar_json(CATALOG_SQL)
    if len(after) != len(before):
        raise ValueError("Recovery changed the owner corpus set")
    for old, new in zip(before, after):
        if new["id"] != old["id"] or new["generation"] != old["generation"] + 1 or \
                new["heap_file"] == old["heap_file"] or new["index_file"] == old["index_file"]:
            raise ValueError("Physical heap/index rebuild proof failed")
    if session.scalar_json(HEAP_SQL) != {"corpora": len(after), "ready": len(after)}:
        raise ValueError("Restored heap proofs are not ready")
    return before, after


def recover(args):
    directory, manifest, archive = load_backup(args.directory, args.expected_archive_sha256,
                                               args.expected_manifest_sha256)
    target = backup.target_sql(args.container)
    # Check source/target before creating even the disposable schema-only DB.
    if target.cluster() == manifest["source_cluster"]:
        raise ValueError("The source cluster cannot be a recovery target")
    target_cluster = target.cluster()
    audit = Journal(args.audit)
    run = uuid.uuid4().hex
    diagnostics = args.audit.parent / ("recovery-" + run + ".private.log")
    schema_diagnostics = args.audit.parent / ("schema-" + run + ".private.log")
    audit.append("intent", protocol=PROTOCOL, run_id=run, archive_sha256=manifest["archive_sha256"],
                 manifest_sha256=args.expected_manifest_sha256,
                 target_cluster=target_cluster, commit_requested=args.commit)
    try:
        with trusted_schema(args.container, archive, schema_diagnostics) as schema:
            with Session(target.command, target.env, diagnostics) as session:
                assert_offline(session)
                quiet = validate_source(session, manifest, schema)
                projections = {t: session.fingerprint(projection_copy(t)) for t in PHYSICAL}
                audit.append("validated", run_id=run, schema=schema, quiet=quiet,
                             logical_tables=len(manifest["tables"]))
                before, after = rebind_and_rebuild(session)
                result = {}
                for table, expected in manifest["tables"].items():
                    result[table] = session.fingerprint(backup.table_copy(table))
                    if table in PHYSICAL:
                        if session.fingerprint(projection_copy(table)) != projections[table]:
                            raise ValueError("Recovery changed private owner/provenance metadata")
                    elif result[table] != expected:
                        raise ValueError("Recovery changed an immutable source, policy, row or receipt")
                if backup.sequence_states(session) != manifest["sequences"]:
                    raise ValueError("Recovery changed application sequence state")
                if session.fingerprint(backup.ACL_SQL) != manifest["acl"] or session.fingerprint(backup.SCHEMA_SQL) != schema:
                    raise ValueError("Recovery changed effective privileges or normal guards")
                assert_offline(session)
                audit.append("prepared", run_id=run, before=before, after=after, tables=result,
                             acl=manifest["acl"], schema=schema, migration=manifest["migration"],
                             extensions=manifest["extensions"], sequences=manifest["sequences"],
                             table_scope=backup.TABLE_SCOPE, schema_format=backup.SCHEMA_FORMAT,
                             external_projection_recovery="isolated_history_not_reauthorized",
                             application_recovery="not_verified")
                if args.commit:
                    session.commit()
                    audit.append("committed", run_id=run)
                else:
                    session.execute("ROLLBACK")
                    audit.append("rolled_back", run_id=run)
        print(json.dumps({"owner_corpora": len(after), "transaction": "committed" if args.commit else "rolled_back",
                          "logical_tables_verified": len(result), "application_recovery": "not_verified"}))
    except Exception:
        audit.append("failed", run_id=run, reason="recovery_not_confirmed")
        raise
    finally:
        audit.close()


def check_result(args):
    _, manifest, _ = load_backup(args.directory, args.expected_archive_sha256,
                                 args.expected_manifest_sha256)
    records = [json.loads(line) for line in backup.private_file(args.audit).read_text().splitlines()]
    if records and records[0].get("protocol") == "career-owner-index-recovery/v1":
        raise backup.LegacyBackupError("Legacy v1 recovery audit requires the historical v1 tool")
    if not records or records[0].get("phase") != "intent" or records[0].get("protocol") != PROTOCOL:
        raise ValueError("Recovery audit intent is missing")
    intent = records[0]
    if any(record.get("run_id") != intent["run_id"] for record in records) or \
            intent.get("archive_sha256") != args.expected_archive_sha256 or \
            intent.get("manifest_sha256") != args.expected_manifest_sha256 or \
            not intent.get("commit_requested") or any(r["phase"] == "rolled_back" for r in records):
        raise ValueError("Recovery audit is not a committed recovery intent")
    prepared = [record for record in records if record["phase"] == "prepared"]
    if len(prepared) != 1:
        raise ValueError("Recovery prepared evidence is missing or ambiguous")
    prepared = prepared[0]
    target = backup.target_sql(args.container)
    if target.cluster() != intent["target_cluster"] or target.cluster() == manifest["source_cluster"]:
        raise ValueError("Recovery audit does not belong to this independent target")
    diagnostic = args.audit.parent / ("verify-" + uuid.uuid4().hex + ".private.log")
    with Session(target.command, target.env, diagnostic) as session:
        assert_offline(session)
        actual = session.execute(backup.TABLES_SQL).decode().splitlines()
        if set(actual) != set(prepared["tables"]):
            raise ValueError("Recovered table set changed")
        session.execute("LOCK TABLE " + ",".join(qualified(t) for t in sorted(actual)) + " IN ACCESS EXCLUSIVE MODE")
        assert_offline(session)
        for table, expected in prepared["tables"].items():
            if session.fingerprint(backup.table_copy(table)) != expected:
                raise ValueError("Recovered state differs from prepared commit evidence")
        if session.fingerprint(backup.ACL_SQL) != prepared["acl"] or \
                session.fingerprint(backup.SCHEMA_SQL) != prepared["schema"] or \
                session.scalar_json(CATALOG_SQL) != prepared["after"] or \
                session.scalar_json(HEAP_SQL) != {"corpora": len(prepared["after"]), "ready": len(prepared["after"])}:
            raise ValueError("Recovered guard, permissions or physical proof changed")
        if session.scalar_json("SELECT json_build_object('version',version,'dirty',dirty) FROM schema_migrations") != prepared["migration"]:
            raise ValueError("Recovered migration state changed")
        extensions = session.scalar_json("SELECT jsonb_object_agg(e.extname,jsonb_build_object('version',e.extversion,'schema',n.nspname)) FROM pg_extension e JOIN pg_namespace n ON n.oid=e.extnamespace")
        if extensions != prepared["extensions"]:
            raise ValueError("Recovered extension state changed")
        if prepared.get("table_scope") != backup.TABLE_SCOPE or prepared.get("schema_format") != backup.SCHEMA_FORMAT or backup.sequence_states(session) != prepared["sequences"]:
            raise ValueError("Recovered application scope or sequence state changed")
        require_quiet(session.scalar_json(quiet_sql(prepared["migration"]["version"])))
    committed = any(r["phase"] in ("committed", "commit_reconciled") for r in records)
    journal = Journal.resume(args.audit)
    try:
        journal.append("verified" if committed else "commit_reconciled", run_id=intent["run_id"])
    finally:
        journal.close()
    print(json.dumps({"owner_corpora": len(prepared["after"]), "index_recovery": "verified",
                      "application_recovery": "not_verified", "commit_reconciled": not committed}))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--directory", type=Path, required=True)
    parser.add_argument("--container", required=True)
    parser.add_argument("--expected-archive-sha256", required=True)
    parser.add_argument("--expected-manifest-sha256", required=True)
    parser.add_argument("--audit", type=Path, required=True)
    parser.add_argument("--commit", action="store_true")
    parser.add_argument("--check-result", action="store_true")
    args = parser.parse_args()
    try:
        if args.check_result:
            if args.commit:
                raise ValueError("Recovery verification cannot also commit")
            check_result(args)
        else:
            recover(args)
        return 0
    except backup.LegacyBackupError:
        parser.exit(2, "Legacy v1 backup/audit is outside v2 recovery scope; use the historical v1 tool or create a new v2 snapshot.\n")
    except (OSError, ValueError, RuntimeError, TypeError, KeyError, subprocess.SubprocessError):
        parser.exit(2, "Private offline recovery failed; inspect private audit/diagnostics. No raw database values were printed.\n")


if __name__ == "__main__":
    raise SystemExit(main())

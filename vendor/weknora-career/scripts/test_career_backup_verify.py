import contextlib
import json
import importlib.util
import io
import os
import shutil
import subprocess
import sys
import urllib.parse
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("career_backup_verify", Path(__file__).with_name("career_backup_verify.py"))
backup = importlib.util.module_from_spec(spec)
spec.loader.exec_module(backup)
env_spec = importlib.util.spec_from_file_location("career_acceptance_env", Path(__file__).with_name("career_acceptance_env.py"))
acceptance = importlib.util.module_from_spec(env_spec)
env_spec.loader.exec_module(acceptance)
import career_index_recover as recovery
from career_recovery_sql import Journal


class BackupBoundaryTests(unittest.TestCase):
    def test_empty_verified_library_does_not_modify_physical_objects(self):
        class EmptySession:
            def scalar_json(self, _query):
                return []
            def execute(self, _query):
                raise AssertionError("empty library must not change DDL")
        self.assertEqual(recovery.rebind_and_rebuild(EmptySession()), ([], []))

    def test_recovery_requires_manifest_checksum_before_any_target_access(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            archive = root / "database.dump"
            archive.write_bytes(b"SYNTHETIC ARCHIVE")
            archive.chmod(0o600)
            archive_hash = backup.archive_digest(archive)
            manifest = {"protocol": backup.PROTOCOL, "table_scope": backup.TABLE_SCOPE,
                        "acl_format": backup.ACL_FORMAT,"schema_format":backup.SCHEMA_FORMAT,
                        "sequence_format":backup.SEQUENCE_FORMAT,"sequence_consistency":"stable-around-dump/v1",
                        "sequences":{},"schema":{"rows":0,"sha256":"a"*64},
                        "acl":{"rows":0,"sha256":"a"*64},"source_cluster":"synthetic-source","extensions":{},
                        "archive_sha256": archive_hash, "migration": {"version": 161, "dirty": False},
                        "tables": {table: {"rows":0,"sha256":"a"*64} for table in recovery.PHYSICAL}}
            backup.write_json(root / "manifest.json", manifest)
            manifest_hash = backup.archive_digest(root / "manifest.json")
            recovery.load_backup(root, archive_hash, manifest_hash)
            with (root / "manifest.json").open("a") as out:
                out.write(" ")
            with self.assertRaisesRegex(ValueError, "manifest checksum"):
                recovery.load_backup(root, archive_hash, manifest_hash)

    def test_recovery_refuses_every_nonquiet_category(self):
        quiet = {"model_permissions": 0, "composition_runs": 0, "interview_runs": 0,
                 "roadmap_runs": 0, "extraction_runs": 0, "composition_intents": 0,
                 "interview_intents": 0, "roadmap_intents": 0, "pending_purges": 0,
                 "pending_cleanup": 0,"embedding_runs":0,"embedding_intents":0}
        recovery.require_quiet(quiet)
        for name in quiet:
            with self.subTest(name=name), self.assertRaises(ValueError):
                recovery.require_quiet({**quiet, name: 1})
        with self.assertRaises(ValueError):
            recovery.require_quiet({})

    def test_recovery_quiet_state_tracks_embedding_without_breaking_old_archives(self):
        self.assertNotIn("career_embedding_runs",recovery.quiet_sql(161))
        self.assertIn("career_embedding_runs",recovery.quiet_sql(162))
        self.assertIn("career_embedding_intents",recovery.quiet_sql(162))
        self.assertIn("status='sending'",recovery.quiet_sql(163))
        self.assertNotIn("career_vector_queries",recovery.quiet_sql(162))
        self.assertIn("career_vector_queries",recovery.quiet_sql(163))
        self.assertNotIn("career_answers",recovery.quiet_sql(163))
        self.assertIn("career_answers",recovery.quiet_sql(164))
        self.assertNotIn("career_agent_sessions",recovery.quiet_sql(164))
        self.assertIn("career_agent_sessions",recovery.quiet_sql(165))
        self.assertIn("career_agent_steps",recovery.quiet_sql(165))
        self.assertIn("'tool_pending'",recovery.quiet_sql(165))
        for invalid in (None,"162",True,160,181):
            with self.assertRaises(ValueError):
                recovery.quiet_sql(invalid)

    def test_recovery_relation_names_cannot_inject_sql(self):
        self.assertEqual(recovery.qualified("public.career_profiles"), '"public"."career_profiles"')
        for table in ("pg_catalog.pg_authid", "public.users;DROP TABLE users", "career_private.x\nCOMMIT"):
            with self.assertRaises(ValueError):
                recovery.qualified(table)

    def test_recovery_journal_is_private_append_only_and_nonoverwriting(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "audit.jsonl"
            journal = Journal(path)
            journal.append("intent", run_id="synthetic")
            journal.close()
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
            with self.assertRaises(FileExistsError):
                Journal(path)
            journal = Journal.resume(path)
            journal.append("rolled_back", run_id="synthetic")
            journal.close()
            self.assertEqual([json.loads(line)["phase"] for line in path.read_text().splitlines()],
                             ["intent", "rolled_back"])

    def test_container_environment_keeps_identity_and_separate_ports(self):
        with tempfile.TemporaryDirectory() as temp:
            state = Path(temp)
            path = acceptance.prepare(state, container_stack=True)
            original = path.read_bytes()
            self.assertEqual(acceptance.prepare(state, container_stack=True).read_bytes(), original)
            values = dict(line.split("=", 1) for line in original.decode().splitlines())
            self.assertEqual(values["DB_PORT"], "65435")
            self.assertEqual(values["SERVER_PORT"], "18082")
            self.assertEqual(len(values["SYSTEM_AES_KEY"]), 32)

    def test_container_rehearsal_cannot_reuse_host_acceptance_identity_directory(self):
        with tempfile.TemporaryDirectory() as temp:
            state = Path(temp)
            path = acceptance.prepare(state)
            original = path.read_bytes()
            with self.assertRaises(ValueError):
                acceptance.prepare(state, container_stack=True)
            self.assertEqual(path.read_bytes(), original)

    def test_archive_hash_uses_the_known_sha256_vector(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "archive"
            path.write_bytes(b"abc")
            path.chmod(0o600)
            self.assertEqual(backup.archive_digest(path),
                             "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")

    def test_private_output_rejects_worktrees_and_insecure_permissions(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / ".git").write_text("gitdir: synthetic")
            with self.assertRaises(ValueError):
                backup.private_directory(root / "data", create=True)
            (root / ".git").unlink()
            root.chmod(0o755)
            with self.assertRaises(ValueError):
                backup.private_directory(root)

    def test_private_files_and_artifacts_cannot_be_replaced(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            target = root / "manifest.json"
            backup.write_json(target, {"synthetic": True})
            self.assertEqual(target.stat().st_mode & 0o777, 0o600)
            with self.assertRaises(FileExistsError):
                backup.write_json(target, {})
            link = root / "link"
            link.symlink_to(target)
            with self.assertRaises(ValueError):
                backup.private_file(link)
            target.chmod(0o644)
            with self.assertRaises(ValueError):
                backup.private_file(target)

    def test_target_scope_rejected_before_any_docker_call(self):
        with patch.object(backup.subprocess, "run") as run:
            for name in ("postgres", "weknora-career-acceptance-postgres-1", "--host=untrusted"):
                with self.assertRaises(ValueError):
                    backup.target_sql(name)
            run.assert_not_called()

    def test_matching_rows_cannot_hide_stale_physical_identity(self):
        report = backup.verification_report(80, [], True, True, True,
                                             {"corpora": 1, "identity_mismatch": 1,"heap_mismatch":0},True,True)
        self.assertFalse(report["preflight_passed"])
        self.assertEqual(report["application_recovery"], "not_verified")
        clean = backup.verification_report(80, [], True, True, True,
                                            {"corpora": 0, "identity_mismatch": 0,"heap_mismatch":0},True,True)
        self.assertTrue(clean["preflight_passed"])
        self.assertEqual(clean["application_recovery"], "not_verified")
        missing_acl = backup.verification_report(80, [], False, True, True,
                                                  {"corpora": 0, "identity_mismatch": 0,"heap_mismatch":0},True,True)
        self.assertFalse(missing_acl["preflight_passed"])

    def test_raw_failures_never_reach_console(self):
        error = io.StringIO()
        with patch("sys.argv", ["backup", "snapshot", "--env-file", "/synthetic",
                                "--directory", "/synthetic"]), \
                patch.object(backup, "snapshot", side_effect=RuntimeError("SYNTHETIC PRIVATE BODY")), \
                contextlib.redirect_stderr(error), self.assertRaises(SystemExit) as result:
            backup.main()
        self.assertEqual(result.exception.code, 2)
        self.assertNotIn("SYNTHETIC PRIVATE BODY", error.getvalue())


class BackupV2Tests(unittest.TestCase):
    def manifest(self, archive_hash):
        return {
            "protocol": backup.PROTOCOL, "table_scope": backup.TABLE_SCOPE,
            "acl_format": backup.ACL_FORMAT, "schema_format": backup.SCHEMA_FORMAT,
            "sequence_format": backup.SEQUENCE_FORMAT, "sequence_consistency": "stable-around-dump/v1",
            "migration": {"version": 172, "dirty": False}, "source_cluster": "synthetic-source",
            "archive_sha256": archive_hash, "tables": {"public.noncareer_records": {"rows": 1, "sha256": "a" * 64}},
            "sequences": {"public.noncareer_records_id_seq": {"rows": 1, "sha256": "b" * 64}},
            "acl": {"rows": 3, "sha256": "c" * 64},
            "schema": {"rows": 5, "sha256": "d" * 64},
            "extensions": {"pg_search": {"version": "0.25.11", "schema": "paradedb"}},
        }

    def files(self, root, change=None):
        archive = root / "database.dump"
        archive.write_bytes(b"SYNTHETIC ARCHIVE")
        archive.chmod(0o600)
        archive_hash = backup.archive_digest(archive)
        manifest = self.manifest(archive_hash)
        if change:
            change(manifest)
        backup.write_json(root / "manifest.json", manifest)
        return manifest, archive_hash, backup.archive_digest(root / "manifest.json")

    def test_latest_quiet_gate_covers_each_new_send_family_and_rejects_future(self):
        for version, first_table in ((166, "career_memory_projections"),
                                     (167, "career_memory_recalls"),
                                     (172, "career_evaluation_runs"),
                                     (173, "career_diagnosis_calls"),
                                     (174, "career_retention_policies")):
            self.assertNotIn(first_table, recovery.quiet_sql(version - 1))
            self.assertIn(first_table, recovery.quiet_sql(version))
        latest = recovery.quiet_sql(175)
        self.assertEqual(latest,recovery.quiet_sql(174),"175 reasons share the existing composition lifecycle and quiet predicates")
        self.assertEqual(recovery.quiet_sql(176),latest,"paired answers reuse the existing answer quiet predicate")
        self.assertEqual(recovery.quiet_sql(177),latest,"the answer expiry index preserves the busy-state fence")
        self.assertEqual(recovery.quiet_sql(178),latest,"observed answer usage does not change delivery state")
        self.assertEqual(recovery.quiet_sql(179),latest,"pricing metadata leaves delivery guards intact")
        self.assertEqual(recovery.quiet_sql(180),latest,"reported usage metadata preserves the terminal-outcome fence")
        self.assertIn("career_retention_previews", latest)
        self.assertIn("WHERE enabled", latest)
        for predicate in ("acknowledged_at IS NULL", "cleanup_state<>'verified'",
                          "lease_until>clock_timestamp()", "career_evaluation_run_cases",
                          "status IN ('queued','running')"):
            self.assertIn(predicate, latest)
        self.assertNotIn("status='unknown'", latest, "terminal delivery facts must remain restorable")
        self.assertNotIn("operation=", latest, "shared composition guards must include rewrite")
        for version in (181, 999, True):
            with self.assertRaises(ValueError):
                recovery.quiet_sql(version)
        for name in ("projection_intents", "projection_unsettled", "projection_cleanup",
                     "memory_recalls", "evaluation_runs", "evaluation_cases", "diagnosis_calls", "diagnosis_intents"):
            with self.subTest(name=name), self.assertRaises(ValueError):
                recovery.require_quiet({name: 1})
        with self.assertRaises(ValueError):
            recovery.require_quiet({"not_a_count": False})

    def test_current_scope_covers_noncareer_tables_and_full_guard_definitions(self):
        self.assertNotIn("LIKE 'career_%'", backup.TABLES_SQL)
        self.assertNotIn("LIKE 'career_%'", backup.ACL_SQL)
        self.assertIn("n.nspname IN('public','career_private')", backup.TABLES_SQL)
        self.assertIn("pg_get_viewdef", backup.SCHEMA_SQL)
        self.assertIn("r.relkind IN('v','m')", backup.SCHEMA_SQL)
        self.assertIn("r.reloptions", backup.SCHEMA_SQL)
        self.assertIn("pg_sequence", backup.SCHEMA_SQL)
        self.assertIn("q.seqincrement", backup.SCHEMA_SQL)
        self.assertIn("a.attacl", backup.ACL_SQL)
        self.assertIn("a.attname", backup.ACL_SQL)
        self.assertIn("a.attnum>0 AND NOT a.attisdropped", backup.ACL_SQL)
        self.assertIn("cardinality(a.attacl)>0", backup.ACL_SQL)
        for security_metadata in ("r.relrowsecurity", "r.relforcerowsecurity", "pg_policy",
                                  "p.polpermissive", "p.polcmd", "p.polroles",
                                  "pg_get_expr(p.polqual,p.polrelid)",
                                  "pg_get_expr(p.polwithcheck,p.polrelid)",
                                  "pg_get_userbyid(role_oid)::text"):
            self.assertIn(security_metadata, backup.SCHEMA_SQL)
        self.assertIn("career_native_index_heap_states", backup.IDENTITY_SQL)
        self.assertIn("pg_relation_filenode(r.oid)", backup.IDENTITY_SQL)

    def test_older_security_scopes_are_rejected_before_target_access(self):
        scopes = (("effective-application-grants/v2", backup.SCHEMA_FORMAT),
                  (backup.ACL_FORMAT, "application-guards/v2"),
                  ("effective-application-grants/v2", "application-guards/v2"))
        for acl_format, schema_format in scopes:
            with self.subTest(acl_format=acl_format, schema_format=schema_format), \
                    tempfile.TemporaryDirectory() as temp:
                root = Path(temp)
                _, archive_hash, manifest_hash = self.files(root, lambda m: m.update(
                    acl_format=acl_format, schema_format=schema_format))
                args = backup.argparse.Namespace(directory=root, container="unused",
                                                 expected_archive_sha256=archive_hash,
                                                 expected_manifest_sha256=manifest_hash,
                                                 report="verification.json", audit=root / "unused.audit",
                                                 commit=False)
                with patch.object(backup, "target_sql", side_effect=AssertionError("target accessed")) as target, \
                        self.assertRaises(ValueError):
                    backup.verify(args)
                target.assert_not_called()
                with patch.object(recovery.backup, "target_sql", side_effect=AssertionError("target accessed")) as target, \
                        self.assertRaises(ValueError):
                    recovery.recover(args)
                target.assert_not_called()
                self.assertFalse(args.audit.exists())

    def test_trusted_manifest_required_before_target_and_v1_never_inherits_v2(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            _manifest, archive_hash, manifest_hash = self.files(root)
            args = backup.argparse.Namespace(directory=root, container="unused",
                                             expected_archive_sha256=archive_hash,
                                             expected_manifest_sha256="0" * 64, report="verification.json")
            with patch.object(backup, "target_sql") as target, self.assertRaises(ValueError):
                backup.verify(args)
            target.assert_not_called()
            backup.load_backup(root, archive_hash, manifest_hash)
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            _manifest, archive_hash, manifest_hash = self.files(root, lambda m: m.update(protocol="career-logical-backup/v1"))
            with self.assertRaises(backup.LegacyBackupError):
                backup.load_backup(root, archive_hash, manifest_hash)
        for version in (160, 181, True):
            manifest = self.manifest("a" * 64)
            manifest["migration"]["version"] = version
            with self.assertRaises(ValueError):
                backup.validate_manifest(manifest)

    def test_legacy_cli_explanation_is_fixed_and_does_not_echo_diagnostics(self):
        err = io.StringIO()
        args = ["backup", "verify", "--directory", "/synthetic", "--container", "synthetic",
                "--expected-archive-sha256", "a" * 64, "--expected-manifest-sha256", "b" * 64]
        with patch("sys.argv", args), patch.object(backup, "verify", side_effect=backup.LegacyBackupError("SYNTHETIC PRIVATE DATA")), \
                contextlib.redirect_stderr(err), self.assertRaises(SystemExit) as result:
            backup.main()
        self.assertEqual(result.exception.code, 2)
        self.assertIn("historical v1 tool", err.getvalue())
        self.assertNotIn("SYNTHETIC PRIVATE DATA", err.getvalue())
        err = io.StringIO()
        args = ["recover", "--directory", "/synthetic", "--container", "synthetic",
                "--expected-archive-sha256", "a" * 64, "--expected-manifest-sha256", "b" * 64,
                "--audit", "/synthetic/audit"]
        with patch("sys.argv", args), patch.object(recovery, "recover", side_effect=recovery.backup.LegacyBackupError("SYNTHETIC PRIVATE DATA")), \
                contextlib.redirect_stderr(err), self.assertRaises(SystemExit) as result:
            recovery.main()
        self.assertEqual(result.exception.code, 2)
        self.assertIn("historical v1 tool", err.getvalue())
        self.assertNotIn("SYNTHETIC PRIVATE DATA", err.getvalue())

    def test_plain_verify_uses_reparsed_archive_and_gates_schema_sequences_heap(self):
        # No psql or Docker participates. This checks the real verify orchestration,
        # including the normalized schema oracle rather than source CHECK text.
        for mismatch in (None, "acl", "schema", "sequences", "heap"):
            with self.subTest(mismatch=mismatch), tempfile.TemporaryDirectory() as temp:
                root = Path(temp)
                manifest, archive_hash, manifest_hash = self.files(root)
                normalized = {"rows": 5, "sha256": "e" * 64}
                self.assertNotEqual(normalized, manifest["schema"])

                class Target:
                    command, env = ["synthetic-not-executed"], {}
                    def cluster(self):
                        return "synthetic-independent-target"
                    def tables(self):
                        return list(manifest["tables"])
                    def migration(self):
                        return manifest["migration"]
                    def extensions(self):
                        return manifest["extensions"]
                    def execute(self, query):
                        if query != backup.SEQUENCES_SQL:
                            raise AssertionError("unexpected query")
                        return b"public.noncareer_records_id_seq\n"
                    def query(self, query):
                        if query != backup.IDENTITY_SQL:
                            raise AssertionError("unexpected query")
                        return json.dumps({"corpora": 1, "identity_mismatch": 0,
                                           "heap_mismatch": int(mismatch == "heap")}).encode()
                    def fingerprint(self, query):
                        if query == backup.ACL_SQL:
                            return {"rows": 4, "sha256": "f" * 64} if mismatch == "acl" else manifest["acl"]
                        if query == backup.SCHEMA_SQL:
                            return manifest["schema"] if mismatch == "schema" else normalized
                        if query == backup.sequence_copy("public.noncareer_records_id_seq"):
                            return {"rows": 1, "sha256": "f" * 64} if mismatch == "sequences" else manifest["sequences"]["public.noncareer_records_id_seq"]
                        if query == backup.table_copy("public.noncareer_records"):
                            return manifest["tables"]["public.noncareer_records"]
                        raise AssertionError("unexpected fingerprint")

                target = Target()
                @contextlib.contextmanager
                def exported(_command, _env):
                    yield target
                @contextlib.contextmanager
                def trusted(container, archive, _diagnostics):
                    self.assertEqual(container, "synthetic-restore")
                    self.assertEqual(archive, (root / "database.dump").resolve())
                    yield normalized

                args = backup.argparse.Namespace(directory=root, container="synthetic-restore",
                                                 expected_archive_sha256=archive_hash,
                                                 expected_manifest_sha256=manifest_hash, report="verification.json")
                with patch.object(backup, "target_sql", return_value=target), \
                        patch.object(backup, "exported_snapshot", exported), \
                        patch("career_recovery_sql.trusted_schema", trusted), contextlib.redirect_stdout(io.StringIO()):
                    status = backup.verify(args)
                report = json.loads((root / "verification.json").read_text())
                self.assertEqual(status, 0 if mismatch is None else 1)
                self.assertEqual(report["preflight_passed"], mismatch is None)
                self.assertEqual(report["application_recovery"], "not_verified")
                self.assertEqual(report["acl_format"], "effective-application-grants/v3")
                self.assertEqual(report["schema_format"], "application-guards/v3")
                self.assertEqual(report["schema_basis"], "trusted-archive-reparsed/v2")
                self.assertEqual(report["external_projection_recovery"], "isolated_history_not_reauthorized")

    def test_snapshot_rejects_sequence_changes_instead_of_claiming_mvcc_proof(self):
        for changed in (True, False):
            with self.subTest(changed=changed), tempfile.TemporaryDirectory() as temp:
                directory = Path(temp) / "backup"
                class Source:
                    snapshot = "A-B"
                    def migration(self):
                        return {"version": 172, "dirty": False}
                    def tables(self):
                        return ["public.noncareer_records"]
                    def fingerprint(self, _query):
                        return {"rows": 0, "sha256": "a" * 64}
                    def cluster(self):
                        return "synthetic-source"
                    def extensions(self):
                        return {}
                @contextlib.contextmanager
                def exported(_command, _env):
                    yield Source()
                before = {"public.noncareer_records_id_seq": {"rows": 1, "sha256": "b" * 64}}
                after = {"public.noncareer_records_id_seq": {"rows": 1, "sha256": "c" * 64}} if changed else before
                args = backup.argparse.Namespace(directory=directory, env_file=Path("/synthetic"),
                                                 psql="not-executed", pg_dump="not-executed")
                with patch.object(backup, "source_environment", return_value={}), \
                        patch.object(backup, "exported_snapshot", exported), \
                        patch.object(backup, "sequence_states", side_effect=[before, after, after]), \
                        patch.object(backup.subprocess, "run", return_value=backup.argparse.Namespace(returncode=0)), \
                        contextlib.redirect_stdout(io.StringIO()):
                    if changed:
                        with self.assertRaisesRegex(ValueError, "Sequence state changed"):
                            backup.snapshot(args)
                        self.assertFalse((directory / "manifest.json").exists())
                    else:
                        backup.snapshot(args)
                        saved = json.loads((directory / "manifest.json").read_text())
                        self.assertEqual(saved["sequences"], before)
                        self.assertEqual(saved["sequence_consistency"], "stable-around-dump/v1")
                        backup.validate_manifest(saved)

    def test_index_recovery_refuses_security_and_sequence_changes_before_physical_rebinding(self):
        expected = {"rows": 0, "sha256": "a" * 64}
        normalized = {"rows": 2, "sha256": "b" * 64}
        changed = {"rows": 1, "sha256": "d" * 64}
        manifest = self.manifest("c" * 64)
        manifest["tables"] = {name: expected for name in recovery.PHYSICAL}
        manifest["sequences"] = {"public.career_identity_seq": expected}
        statements = []
        class Session:
            def execute(self, query):
                statements.append(query)
                if query.startswith("SELECT system_identifier"):
                    return b"synthetic-target"
                if query == backup.TABLES_SQL:
                    return ("\n".join(manifest["tables"]) + "\n").encode()
                if query.startswith("LOCK TABLE"):
                    return b""
                if query == backup.SEQUENCES_SQL:
                    return b"public.career_identity_seq\n"
                raise AssertionError("unexpected query")
            def scalar_json(self, query):
                if query == recovery.PEERS_SQL:
                    return {"peers": 0}
                if "schema_migrations" in query:
                    return manifest["migration"]
                if "pg_extension" in query:
                    return manifest["extensions"]
                raise AssertionError("quiet gate should not run after an integrity mismatch")
            def fingerprint(self, query):
                if query == backup.SCHEMA_SQL:
                    return changed if mismatch == "schema" else normalized
                if query == backup.ACL_SQL:
                    return changed if mismatch == "acl" else manifest["acl"]
                if query == backup.sequence_copy("public.career_identity_seq"):
                    return changed if mismatch == "sequence" else expected
                return expected
        for mismatch, message in (("acl", "permission state"), ("schema", "guard/schema"),
                                  ("sequence", "sequence state")):
            with self.subTest(mismatch=mismatch):
                statements.clear()
                with self.assertRaisesRegex(ValueError, message):
                    recovery.validate_source(Session(), manifest, normalized)
                self.assertFalse(any("DISABLE TRIGGER" in q or "REINDEX" in q for q in statements))

    def test_sequence_state_reads_are_bounded_and_never_advance_a_counter(self):
        class SequenceSource:
            def execute(self, query):
                self.query = query
                return b"public.record_id_seq\n"
            def fingerprint(self, query):
                self.copy = query
                return {"rows": 1, "sha256": "a" * 64}
        source = SequenceSource()
        self.assertEqual(backup.sequence_states(source), {
            "public.record_id_seq": {"rows": 1, "sha256": "a" * 64}})
        self.assertIn("'last_value',last_value,'is_called',is_called", source.copy)
        self.assertNotIn("log_cnt", source.copy)
        self.assertNotIn("nextval", source.copy)
        self.assertNotIn("setval", source.copy)
        for name in ("other.record_id_seq", "public.seq;SELECT secret", "public.x\nCOMMIT"):
            with self.assertRaises(ValueError):
                backup.sequence_copy(name)


class MigrationScriptBoundaryTests(unittest.TestCase):
    # Copy the wrapper into a disposable project so neither the user's .env nor
    # a real migrate executable/database can participate in these tests.
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="career migration fixture ")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.project = self.root / "project with spaces"
        script_dir = self.project / "scripts"
        script_dir.mkdir(parents=True)
        self.script = script_dir / "migrate.sh"
        shutil.copyfile(Path(__file__).with_name("migrate.sh"), self.script)
        self.bin = self.root / "fake tools"
        self.bin.mkdir()
        self.capture = self.root / "migrate-args.json"
        self.encoder_capture = self.root / "encoder-args.txt"
        self.marker = self.root / "must-not-execute"
        self.migrations = self.root / ("migration files $(touch " + self.marker.name + ")")
        helper = self.root / "fake_migrate.py"
        helper.write_text(
            "import json,os,sys\n"
            "from pathlib import Path\n"
            "args=sys.argv[1:]\n"
            "Path(os.environ['MIGRATE_CAPTURE']).write_text(json.dumps(args))\n"
            "if args and args[0]=='create':\n"
            " d=Path(args[args.index('-dir')+1]);d.mkdir(parents=True,exist_ok=True)\n"
            " (d/'000001_fixture.up.sql').touch();(d/'000001_fixture.down.sql').touch()\n"
            "if os.environ.get('MIGRATE_FAKE_LEAK')=='1':\n"
            " detail=os.environ.get('DB_PASSWORD','')+' '+os.environ.get('DB_URL','')\n"
            " if '-database' in args:detail+=' '+args[args.index('-database')+1]\n"
            " print(detail);print(json.dumps(detail),file=sys.stderr)\n"
            "if args and args[-1]=='version':print(os.environ.get('MIGRATE_FAKE_VERSION','170'))\n"
            "else:print('synthetic migration command')\n"
            "raise SystemExit(int(os.environ.get('MIGRATE_FAKE_EXIT','0')))\n"
        )
        migrate = self.bin / "migrate"
        migrate.write_text('#!/bin/bash\nexec "$TEST_PYTHON" "$MIGRATE_HELPER" "$@"\n')
        migrate.chmod(0o700)
        python = self.bin / "python3"
        python.write_text(
            '#!/bin/bash\n'
            'if [ "$1" = "-" ]; then printf "%s\\n" "$@" > "$ENCODER_CAPTURE"; fi\n'
            'exec "$TEST_PYTHON" "$@"\n'
        )
        python.chmod(0o700)
        self.env = {key: value for key, value in os.environ.items()
                    if not key.startswith("DB_") and key != "MIGRATIONS_DIR"}
        self.env.update(
            PATH=str(self.bin) + os.pathsep + os.environ.get("PATH", ""),
            TEST_PYTHON=sys.executable, MIGRATE_HELPER=str(helper),
            MIGRATE_CAPTURE=str(self.capture), ENCODER_CAPTURE=str(self.encoder_capture),
            MIGRATIONS_DIR=str(self.migrations), DB_HOST="db.invalid",
            DB_PORT="5432", DB_USER="user with space", DB_NAME="personal db",
            DB_PASSWORD="SYNTHETIC_DEFAULT_SECRET",
        )

    def run_script(self, *args, **settings):
        env = {**self.env, **settings}
        if self.capture.exists():
            self.capture.unlink()
        result = subprocess.run(["/bin/bash", str(self.script), *args], cwd=self.project,
                                env=env, capture_output=True, text=True, timeout=5)
        captured = json.loads(self.capture.read_text()) if self.capture.exists() else None
        console = result.stdout + result.stderr
        self.assertNotIn(env["DB_PASSWORD"], console)
        self.assertNotIn(urllib.parse.quote(env["DB_PASSWORD"], safe=""), console)
        if env.get("DB_URL"):
            self.assertNotIn(env["DB_URL"], console)
        return result, captured

    def test_password_is_environment_data_not_python_or_shell_source(self):
        password = ("quote'\" spaces $(touch " + str(self.marker) + ") "
                    "');__import__('pathlib').Path('must-not-execute').touch();print('")
        result, args = self.run_script("up", DB_PASSWORD=password)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(args[:3], ["-path", str(self.migrations), "-database"])
        self.assertEqual(args[4:], ["up"])
        parts = urllib.parse.urlsplit(args[3])
        self.assertEqual(urllib.parse.unquote(parts.password), password)
        self.assertEqual(urllib.parse.unquote(parts.username), self.env["DB_USER"])
        self.assertEqual(urllib.parse.unquote(parts.path[1:]), self.env["DB_NAME"])
        self.assertEqual(urllib.parse.parse_qs(parts.query)["sslmode"], ["disable"])
        self.assertEqual(self.encoder_capture.read_text(), "-\n")
        self.assertFalse(self.marker.exists())
        self.assertFalse((self.project / self.marker.name).exists())

    def test_explicit_tls_mode_is_preserved_verbatim(self):
        for mode in ("require", "prefer", "verify-ca", "verify-full", "disable", ""):
            with self.subTest(mode=mode):
                url = ("postgres://user:SYNTHETIC_URL_SECRET@db.invalid/db?sslmode="
                       + mode + "&application_name=two%20words")
                result, args = self.run_script("version", DB_URL=url)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(args[3], url)
                self.assertNotIn("SYNTHETIC_URL_SECRET", result.stdout + result.stderr)

    def test_absent_tls_mode_keeps_existing_local_default_and_other_query_bytes(self):
        for url in ("postgres://u:s@db.invalid/db",
                    "postgres://u:s@db.invalid/sslmode=require?application_name=two%20words"):
            with self.subTest(url=url):
                result, args = self.run_script("version", DB_URL=url)
                self.assertEqual(result.returncode, 0, result.stderr)
                parts = urllib.parse.urlsplit(args[3])
                self.assertEqual(urllib.parse.parse_qs(parts.query)["sslmode"], ["disable"])
                if "application_name" in url:
                    self.assertIn("application_name=two%20words", parts.query)

    def test_paths_names_and_versions_remain_single_cli_arguments(self):
        for command, value in (("down", None), ("version", None), ("force", "-1"),
                               ("goto", "7 8"), ("create", "name with spaces $(touch must-not-execute)")):
            with self.subTest(command=command):
                result, args = self.run_script(command, *([] if value is None else [value]))
                self.assertEqual(result.returncode, 0, result.stderr)
                if command == "create":
                    self.assertEqual(args, ["create", "-ext", "sql", "-dir",
                                            str(self.migrations), "-seq", "--", value])
                else:
                    self.assertEqual(args[:3], ["-path", str(self.migrations), "-database"])
                    expected = [command] if value is None else [command, "--", value]
                    self.assertEqual(args[4:], expected)
                self.assertFalse((self.project / self.marker.name).exists())

    def test_invalid_url_fails_without_secret_diagnostics_or_cli_invocation(self):
        result, args = self.run_script("up", DB_URL="postgres://u:SYNTHETIC_URL_SECRET@[broken/db")
        self.assertNotEqual(result.returncode, 0)
        self.assertIsNone(args)
        self.assertIn("database connection settings are invalid", result.stderr)
        self.assertNotIn("SYNTHETIC_URL_SECRET", result.stderr)

    def test_migration_failure_remains_failure_without_false_success_message(self):
        result, _args = self.run_script("up", MIGRATE_FAKE_EXIT="7")
        self.assertEqual(result.returncode, 7)
        self.assertNotIn("exited successfully", result.stdout)

    def test_native_diagnostics_never_replay_secrets_even_on_success(self):
        url = "postgres://u:SYNTHETIC_URL_SECRET@db.invalid/db?sslmode=require"
        for command, value in (("up", None), ("down", None), ("force", "-1"),
                               ("goto", "170"), ("create", "controlled_name")):
            for code in ("0", "7"):
                with self.subTest(command=command, code=code):
                    result, _args = self.run_script(
                        command, *([] if value is None else [value]), DB_URL=url,
                        MIGRATE_FAKE_LEAK="1", MIGRATE_FAKE_EXIT=code)
                    self.assertEqual(result.returncode, int(code))
                    self.assertNotIn("SYNTHETIC_URL_SECRET", result.stdout + result.stderr)
                    if code != "0":
                        self.assertIn("exit 7", result.stderr)
                        self.assertNotIn("exited successfully", result.stdout)

    def test_version_displays_only_canonical_numeric_or_dirty_output(self):
        for output in ("0", "170", "170 (dirty)"):
            with self.subTest(output=output):
                result, _args = self.run_script("version", MIGRATE_FAKE_VERSION=output)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertIn(output, result.stdout)
        for output in ("001", "-1", "170 dirty", " 170", "170\nSYNTHETIC_DIAGNOSTIC"):
            with self.subTest(output=output):
                result, _args = self.run_script("version", MIGRATE_FAKE_VERSION=output)
                self.assertNotEqual(result.returncode, 0)
                self.assertNotIn("SYNTHETIC_DIAGNOSTIC", result.stdout + result.stderr)
                self.assertIn("unexpected output", result.stderr)
        result, _args = self.run_script("version", MIGRATE_FAKE_LEAK="1")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("unexpected output", result.stderr)

    def test_missing_encoder_refuses_raw_password_fallback(self):
        (self.bin / "python3").unlink()
        (self.bin / "dirname").symlink_to(shutil.which("dirname"))
        result, args = self.run_script("up", PATH=str(self.bin))
        self.assertNotEqual(result.returncode, 0)
        self.assertIsNone(args)
        self.assertIn("python3 is required", result.stderr)


if __name__ == "__main__":
    unittest.main()

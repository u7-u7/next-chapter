#!/usr/bin/env python3
"""Consistent local application backup and isolated restore diagnostics.

This does not reset a database, rebind physical indexes, copy master keys, or
declare application recovery complete. Data and diagnostics stay outside Git.
"""
import argparse
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import uuid
import subprocess

PROTOCOL = "career-logical-backup/v2"
TABLE_SCOPE = "public-career_private/all-application-tables/v1"
ACL_FORMAT = "effective-application-grants/v3"
SCHEMA_FORMAT = "application-guards/v3"
SEQUENCE_FORMAT = "logical-sequence-state/v1"
MIN_MIGRATION, MAX_MIGRATION = 161, 180
CHECKOUT = Path(__file__).resolve().parents[1]
# Extension-owned relations are recreated by their pinned extension, rather
# than counted as application rows. Ordinary public tables are no longer omitted.
TABLES_SQL = """SELECT n.nspname||'.'||c.relname FROM pg_class c
 JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname IN('public','career_private') AND c.relkind IN('r','p')
 AND NOT EXISTS(SELECT 1 FROM pg_depend d WHERE d.classid='pg_class'::regclass
 AND d.objid=c.oid AND d.refclassid='pg_extension'::regclass AND d.deptype='e')
 ORDER BY 1"""
SEQUENCES_SQL = TABLES_SQL.replace("c.relkind IN('r','p')", "c.relkind='S'")
# Normalize NULL ACLs to PostgreSQL defaults, then sort effective grants. Column
# grants are additive to relation grants; empty column ACLs grant nothing. These
# v3 scopes cannot be inferred from historical fingerprints that omitted them.
ACL_SQL = """COPY (WITH objects(kind,schema_name,name,args,owner_id,grants) AS (
 SELECT 'schema',n.nspname,n.nspname,'',n.nspowner,
 COALESCE(n.nspacl,acldefault('n',n.nspowner))
 FROM pg_namespace n WHERE n.nspname IN('public','career_private')
 UNION ALL
 SELECT 'relation',n.nspname,c.relname,'',c.relowner,
 COALESCE(c.relacl,acldefault(CASE WHEN c.relkind='S' THEN 's'::"char" ELSE 'r'::"char" END,c.relowner))
 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname IN('public','career_private')
 UNION ALL
 SELECT 'column',n.nspname,c.relname,a.attname,c.relowner,a.attacl
 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 JOIN pg_attribute a ON a.attrelid=c.oid
 WHERE n.nspname IN('public','career_private') AND c.relkind IN('r','p','v','m','f')
 AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL AND cardinality(a.attacl)>0
 UNION ALL
 SELECT 'function',n.nspname,p.proname,pg_get_function_identity_arguments(p.oid),p.proowner,
 COALESCE(p.proacl,acldefault('f',p.proowner))
 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
 WHERE n.nspname IN('public','career_private')
 ), normalized AS (
 SELECT jsonb_build_object('kind',o.kind,'schema',o.schema_name,'name',o.name,'arguments',o.args,
 'owner',pg_get_userbyid(o.owner_id),'acl',COALESCE((
 SELECT jsonb_agg(jsonb_build_object('grantor',pg_get_userbyid(a.grantor),
 'grantee',CASE WHEN a.grantee=0 THEN 'PUBLIC' ELSE pg_get_userbyid(a.grantee) END,
 'privilege',a.privilege_type,'grantable',a.is_grantable)
 ORDER BY pg_get_userbyid(a.grantor),a.grantee=0,pg_get_userbyid(a.grantee),a.privilege_type,a.is_grantable)
 FROM aclexplode(o.grants) a),'[]'::jsonb)) AS item FROM objects o
 ) SELECT item FROM normalized ORDER BY item::text COLLATE "C") TO STDOUT"""
IDENTITY_SQL = """SELECT json_build_object('corpora',count(*),
 'identity_mismatch',count(*) FILTER(WHERE
 c.relation_oid IS DISTINCT FROM r.oid OR c.index_oid IS DISTINCT FROM i.oid OR
 c.index_filenode IS DISTINCT FROM pg_relation_filenode(i.oid)),
 'heap_mismatch',count(*) FILTER(WHERE h.corpus_id IS NULL OR h.needs_rebuild IS DISTINCT FROM false
 OR h.verified_at IS NULL OR h.generation>c.generation OR
 h.relation_filenode IS DISTINCT FROM pg_relation_filenode(r.oid)))
 FROM career_native_index_corpora c
 LEFT JOIN pg_namespace n ON n.nspname='career_private'
 LEFT JOIN pg_class r ON r.relnamespace=n.oid AND r.relname=c.relation_name
 LEFT JOIN pg_class i ON i.relnamespace=n.oid AND i.relname=c.index_name
 LEFT JOIN career_native_index_heap_states h ON h.corpus_id=c.id"""

# Recovery must verify the guards themselves, not merely data/ACLs protected by
# them. RLS flags and policies affect access even without changing table data or
# ordinary grants. Role names keep policy fingerprints independent of cluster OIDs.
SCHEMA_SQL = """COPY (WITH relations AS (
 SELECT c.*,n.nspname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname IN('public','career_private')
), definitions AS (
 SELECT jsonb_build_object('kind','column','schema',r.nspname,'relation',r.relname,
 'name',a.attname,'type',format_type(a.atttypid,a.atttypmod),'not_null',a.attnotnull,
 'identity',a.attidentity,'generated',a.attgenerated,
 'default',pg_get_expr(d.adbin,d.adrelid)) AS item
 FROM relations r JOIN pg_attribute a ON a.attrelid=r.oid
 LEFT JOIN pg_attrdef d ON d.adrelid=r.oid AND d.adnum=a.attnum
 WHERE r.relkind IN('r','p','v','m','f','S') AND a.attnum>0 AND NOT a.attisdropped
 UNION ALL
 SELECT jsonb_build_object('kind','constraint','schema',r.nspname,'relation',r.relname,
 'name',c.conname,'definition',pg_get_constraintdef(c.oid),'validated',c.convalidated)
 FROM relations r JOIN pg_constraint c ON c.conrelid=r.oid
 UNION ALL
 SELECT jsonb_build_object('kind','trigger','schema',r.nspname,'relation',r.relname,
 'name',t.tgname,'definition',pg_get_triggerdef(t.oid),'enabled',t.tgenabled)
 FROM relations r JOIN pg_trigger t ON t.tgrelid=r.oid WHERE NOT t.tgisinternal
 UNION ALL
 SELECT jsonb_build_object('kind','row_security','schema',r.nspname,'relation',r.relname,
 'enabled',r.relrowsecurity,'forced',r.relforcerowsecurity)
 FROM relations r WHERE r.relkind IN('r','p')
 UNION ALL
 SELECT jsonb_build_object('kind','policy','schema',r.nspname,'relation',r.relname,
 'name',p.polname,'permissive',p.polpermissive,'command',p.polcmd,
 'roles',(SELECT COALESCE(jsonb_agg(role_name ORDER BY role_name COLLATE "C"),'[]'::jsonb)
 FROM (SELECT CASE WHEN role_oid=0 THEN 'PUBLIC' ELSE pg_get_userbyid(role_oid)::text END AS role_name
 FROM unnest(p.polroles) AS roles(role_oid)) role_names),
 'using',pg_get_expr(p.polqual,p.polrelid),'with_check',pg_get_expr(p.polwithcheck,p.polrelid))
 FROM relations r JOIN pg_policy p ON p.polrelid=r.oid
 UNION ALL
 SELECT jsonb_build_object('kind','index','schema',r.nspname,'name',r.relname,
 'definition',pg_get_indexdef(r.oid)) FROM relations r WHERE r.relkind IN('i','I')
 UNION ALL
 SELECT jsonb_build_object('kind','view','schema',r.nspname,'name',r.relname,
 'materialized',r.relkind='m','options',r.reloptions,'definition',pg_get_viewdef(r.oid,false))
 FROM relations r WHERE r.relkind IN('v','m')
 UNION ALL
 SELECT jsonb_build_object('kind','sequence','schema',r.nspname,'name',r.relname,
 'type',format_type(q.seqtypid,NULL),'start',q.seqstart,'increment',q.seqincrement,
 'minimum',q.seqmin,'maximum',q.seqmax,'cache',q.seqcache,'cycle',q.seqcycle)
 FROM relations r JOIN pg_sequence q ON q.seqrelid=r.oid
 UNION ALL
 SELECT jsonb_build_object('kind','function','schema',n.nspname,'name',p.proname,
 'arguments',pg_get_function_identity_arguments(p.oid),'definition',pg_get_functiondef(p.oid))
 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
 WHERE n.nspname IN('public','career_private') AND p.prokind<>'a'
 AND NOT EXISTS(SELECT 1 FROM pg_depend d WHERE d.classid='pg_proc'::regclass
 AND d.objid=p.oid AND d.refclassid='pg_extension'::regclass AND d.deptype='e')
) SELECT item FROM definitions ORDER BY item::text COLLATE "C") TO STDOUT"""


def private_directory(value, create=False):
    path = Path(value).expanduser().absolute()
    if path.is_symlink():
        raise ValueError("Backup directory must not be a symlink")
    path = path.resolve()
    if path == CHECKOUT or CHECKOUT in path.parents:
        raise ValueError("Backup state must be outside the source checkout")
    if any((parent / ".git").exists() for parent in (path, *path.parents)):
        raise ValueError("Backup state must be outside Git worktrees")
    if create:
        path.mkdir(mode=0o700, parents=True, exist_ok=True)
    if not path.is_dir() or stat.S_IMODE(path.stat().st_mode) & 0o077:
        raise ValueError("Backup directory must be private (0700)")
    return path


def private_file(path):
    if path.is_symlink() or not path.is_file() or stat.S_IMODE(path.stat().st_mode) & 0o077:
        raise ValueError("Backup/configuration files must be private regular files")
    return path


def write_json(path, value):
    fd = os.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as out:
        json.dump(value, out, sort_keys=True)


def identifier(value):
    return '"' + value.replace('"', '""') + '"'


def table_copy(table):
    parts = table.split(".", 1)
    if len(parts) != 2 or parts[0] not in ("public", "career_private"):
        raise ValueError("Unexpected backup table scope")
    return "COPY (SELECT to_jsonb(t) FROM " + ".".join(map(identifier, parts)) + \
        ' t ORDER BY to_jsonb(t)::text COLLATE "C") TO STDOUT'


def qualified_name(name):
    if not isinstance(name, str) or not re.fullmatch(r"(?:public|career_private)\.[a-z][a-z0-9_]*", name):
        raise ValueError("Unexpected application relation identifier")
    return ".".join(map(identifier, name.split(".", 1)))


def sequence_copy(name):
    return "COPY (SELECT jsonb_build_object('last_value',last_value,'is_called',is_called) FROM " + qualified_name(name) + ") TO STDOUT"


def sequence_states(sql):
    names = sql.execute(SEQUENCES_SQL).decode().splitlines()
    return {name: sql.fingerprint(sequence_copy(name)) for name in names}


class LegacyBackupError(ValueError):
    """A historical scope cannot inherit the current verification guarantee."""


def validate_manifest(manifest):
    if manifest.get("protocol") == "career-logical-backup/v1":
        raise LegacyBackupError("Legacy v1 requires its historical limited-scope tool or a new v2 backup")
    formats = (("protocol", PROTOCOL), ("table_scope", TABLE_SCOPE),
               ("acl_format", ACL_FORMAT), ("schema_format", SCHEMA_FORMAT),
               ("sequence_format", SEQUENCE_FORMAT),
               ("sequence_consistency", "stable-around-dump/v1"))
    if any(manifest.get(key) != value for key, value in formats):
        raise ValueError("Unsupported backup protocol or verification scope")
    migration = manifest.get("migration", {})
    if type(migration.get("version")) is not int or not MIN_MIGRATION <= migration["version"] <= MAX_MIGRATION or migration.get("dirty") is not False:
        raise ValueError("Unsupported or dirty backup migration")
    for group in ("tables", "sequences"):
        if not isinstance(manifest.get(group), dict):
            raise ValueError("Backup application object fingerprints are missing")
        for name, value in manifest[group].items():
            qualified_name(name)
            if not isinstance(value, dict) or type(value.get("rows")) is not int or value["rows"] < 0 or not isinstance(value.get("sha256"), str) or not re.fullmatch(r"[0-9a-f]{64}", value["sha256"]):
                raise ValueError("Invalid backup object fingerprint")
    for name in ("schema", "acl"):
        value = manifest.get(name)
        if not isinstance(value, dict) or type(value.get("rows")) is not int or value["rows"] < 0 or not isinstance(value.get("sha256"), str) or not re.fullmatch(r"[0-9a-f]{64}", value["sha256"]):
            raise ValueError("Backup protection fingerprint is missing or invalid")
    if not isinstance(manifest.get("source_cluster"), str) or not manifest["source_cluster"] or not isinstance(manifest.get("extensions"), dict):
        raise ValueError("Backup cluster or extension identity is missing")


def load_backup(directory, expected_archive, expected_manifest):
    directory = private_directory(directory)
    path = private_file(directory / "manifest.json")
    if not isinstance(expected_manifest, str) or not re.fullmatch(r"[0-9a-f]{64}", expected_manifest) or archive_digest(path) != expected_manifest:
        raise ValueError("Trusted manifest checksum mismatch")
    manifest = json.loads(path.read_text())
    validate_manifest(manifest)
    archive = private_file(directory / "database.dump")
    if not isinstance(expected_archive, str) or not re.fullmatch(r"[0-9a-f]{64}", expected_archive) or archive_digest(archive) != expected_archive or manifest.get("archive_sha256") != expected_archive:
        raise ValueError("Trusted archive checksum mismatch")
    return directory, manifest, archive


class SQL:
    def __init__(self, command, env, snapshot=None):
        self.command, self.env, self.snapshot = command, env, snapshot

    def statement(self, query):
        start = "BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;"
        if self.snapshot:
            if not re.fullmatch(r"[0-9A-Fa-f-]+", self.snapshot):
                raise ValueError("Invalid exported snapshot")
            start += "SET TRANSACTION SNAPSHOT '" + self.snapshot + "';"
        return start + "SET TIME ZONE 'UTC';SET LOCAL statement_timeout='30s';SET LOCAL lock_timeout='5s';" + query + ";COMMIT;"

    def query(self, query):
        result = subprocess.run(self.command, input=self.statement(query).encode(),
                                env=self.env, capture_output=True, timeout=40)
        if result.returncode:
            # Driver messages may include private values; never echo them.
            raise RuntimeError("Private database query failed")
        return result.stdout

    def execute(self, query):
        return self.query(query)

    def fingerprint(self, query):
        # COPY is streamed: originals/ciphertext never need a second whole-table
        # copy in memory, and no row content is written into the manifest.
        with subprocess.Popen(self.command, env=self.env, stdin=subprocess.PIPE,
                              stdout=subprocess.PIPE, stderr=subprocess.DEVNULL) as process:
            process.stdin.write(self.statement(query).encode())
            process.stdin.close()
            digest, rows = hashlib.sha256(), 0
            for block in iter(lambda: process.stdout.read(65536), b""):
                digest.update(block)
                rows += block.count(b"\n")
            if process.wait(timeout=40):
                raise RuntimeError("Private table fingerprint failed")
        return {"rows": rows, "sha256": digest.hexdigest()}

    def tables(self):
        return self.query(TABLES_SQL).decode().splitlines()

    def migration(self):
        return json.loads(self.query("SELECT json_build_object('version',version,'dirty',dirty) FROM schema_migrations"))

    def cluster(self):
        return self.query("SELECT system_identifier FROM pg_control_system()").decode().strip()

    def extensions(self):
        return json.loads(self.query("SELECT jsonb_object_agg(e.extname,"
                                     "jsonb_build_object('version',e.extversion,'schema',n.nspname)) "
                                     "FROM pg_extension e JOIN pg_namespace n ON n.oid=e.extnamespace"))


def archive_digest(path):
    digest = hashlib.sha256()
    with private_file(path).open("rb") as data:
        for block in iter(lambda: data.read(65536), b""):
            digest.update(block)
    return digest.hexdigest()


@contextmanager
def exported_snapshot(command, env):
    with subprocess.Popen(command, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL, text=True) as keeper:
        try:
            keeper.stdin.write("BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;\n"
                               "SET idle_in_transaction_session_timeout='5min';\n"
                               "SELECT pg_export_snapshot();\n")
            keeper.stdin.flush()
            token = keeper.stdout.readline().strip()
            if not re.fullmatch(r"[0-9A-Fa-f-]+", token):
                raise RuntimeError("Database snapshot export failed")
            yield SQL(command, env, token)
        finally:
            if keeper.poll() is None:
                keeper.stdin.write("ROLLBACK;\n\\q\n")
                keeper.stdin.flush()
                keeper.wait(timeout=10)


def source_environment(path):
    values = dict(line.split("=", 1) for line in private_file(Path(path)).read_text().splitlines()
                  if line and not line.startswith("#") and "=" in line)
    if values.get("DB_HOST") not in ("127.0.0.1", "localhost", "::1") or \
            not values.get("DB_NAME", "").startswith("career_"):
        raise ValueError("This rehearsal accepts only local Career acceptance databases")
    env = os.environ.copy()
    for output, key in (("PGHOST", "DB_HOST"), ("PGPORT", "DB_PORT"),
                        ("PGUSER", "DB_USER"), ("PGDATABASE", "DB_NAME"),
                        ("PGPASSWORD", "DB_PASSWORD")):
        if not values.get(key):
            raise ValueError("Incomplete private database configuration")
        env[output] = values[key]
    env["PGCONNECT_TIMEOUT"] = "5"
    return env


def snapshot(args):
    directory = private_directory(args.directory, create=True)
    if (directory / "manifest.json").exists() or (directory / "database.dump").exists():
        raise ValueError("Use a new backup directory; existing evidence is retained")
    env = source_environment(args.env_file)
    psql = [args.psql, "-X", "-Atq", "-v", "ON_ERROR_STOP=1"]
    with exported_snapshot(psql, env) as sql:
        migration = sql.migration()
        if type(migration.get("version")) is not int or not MIN_MIGRATION <= migration["version"] <= MAX_MIGRATION or migration["dirty"]:
            raise ValueError("An unsupported or dirty database is not a successful backup baseline")
        sequences = sequence_states(sql)
        fd = os.open(directory / "database.dump", os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        with os.fdopen(fd, "wb") as out:
            result = subprocess.run([args.pg_dump, "-Fc", "--snapshot", sql.snapshot,
                                     "--lock-wait-timeout=5s"], env=env, stdout=out,
                                    stderr=subprocess.DEVNULL, timeout=300)
        if result.returncode:
            raise RuntimeError("Consistent database dump failed")
        if sequence_states(sql) != sequences:
            raise ValueError("Sequence state changed during the dump; freeze the source before retrying")
        tables = {name: sql.fingerprint(table_copy(name)) for name in sql.tables()}
        manifest = {"protocol": PROTOCOL, "migration": migration,
                    "source_cluster": sql.cluster(), "tables": tables,
                    "table_scope": TABLE_SCOPE,
                    "acl": sql.fingerprint(ACL_SQL), "acl_format": ACL_FORMAT,
                    "schema": sql.fingerprint(SCHEMA_SQL), "schema_format": SCHEMA_FORMAT,
                    "sequences": sequences, "sequence_format": SEQUENCE_FORMAT,
                    "sequence_consistency": "stable-around-dump/v1",
                    "extensions": sql.extensions(),
                    "archive_sha256": archive_digest(directory / "database.dump")}
        if sequence_states(sql) != sequences:
            raise ValueError("Sequence state changed during backup verification; source is not frozen")
        write_json(directory / "manifest.json", manifest)
        write_json(directory / "checksums.json", {"archive_sha256": manifest["archive_sha256"],
                                                  "manifest_sha256": archive_digest(directory / "manifest.json")})
        print("Consistent private backup created:", len(tables), "table fingerprints and ACL metadata.")


def target_sql(container, database=None):
    if not re.fullmatch(r"weknora-career-restore-[a-z0-9-]+", container):
        raise ValueError("Target must be an explicitly named disposable Career restore container")
    result = subprocess.run(["docker", "inspect", "--format",
                             '{{index .Config.Labels "weknora.career.recovery"}}', container],
                            capture_output=True, text=True, check=True)
    if result.stdout.strip() != container:
        raise ValueError("Target recovery ownership label does not match")
    # TCP avoids the entrypoint's temporary Unix-socket initialization server.
    if database is not None and not re.fullmatch(r"career_restore_schema_[0-9a-f]{32}", database):
        raise ValueError("Unexpected recovery schema database")
    command = ["docker", "exec", "-i", container, "sh", "-ec",
                'PGPASSWORD="$POSTGRES_PASSWORD" exec psql -h 127.0.0.1 '
                '-U "$POSTGRES_USER" -d ' + ('"$1"' if database else '"$POSTGRES_DB"') +
                ' -X -Atq -v ON_ERROR_STOP=1']
    if database is not None:
        command.extend(["sh", database])
    return SQL(command, os.environ.copy())


def verification_report(tables, mismatches, acl_matches, migration_matches, extensions_match, identity,
                        schema_matches, sequences_match):
    return {"protocol": PROTOCOL, "table_scope": TABLE_SCOPE,
            "acl_format": ACL_FORMAT, "schema_format": SCHEMA_FORMAT,
            "logical_tables_checked": tables, "mismatched_tables": mismatches,
            "acl_matches": acl_matches, "migration_matches": migration_matches,
            "extensions_match": extensions_match, "schema_matches": schema_matches,
            "schema_basis": "trusted-archive-reparsed/v2", "sequences_match": sequences_match,
            "index_identity": identity,
            "preflight_passed": not mismatches and acl_matches and migration_matches and
            extensions_match and schema_matches and sequences_match and
            not identity["identity_mismatch"] and not identity["heap_mismatch"],
            "external_projection_recovery": "isolated_history_not_reauthorized",
            "application_recovery": "not_verified"}


def verify(args):
    directory, manifest, archive = load_backup(args.directory, args.expected_archive_sha256,
                                                args.expected_manifest_sha256)
    target = target_sql(args.container)
    if target.cluster() == manifest["source_cluster"]:
        raise ValueError("Restore verification must use an independent cluster")
    # Reparse the known archive on this engine. pg_restore can normalize CHECK
    # trees, so the source's definition text is evidence, not the comparison oracle.
    from career_recovery_sql import trusted_schema
    diagnostics = directory / ("verify-schema-" + uuid.uuid4().hex + ".private.log")
    with trusted_schema(args.container, archive, diagnostics) as expected_schema:
        with exported_snapshot(target.command, target.env) as sql:
            if sql.cluster() == manifest["source_cluster"]:
                raise ValueError("Restore verification must use an independent cluster")
            actual_tables = sql.tables()
            expected = manifest["tables"]
            mismatches = sorted(set(actual_tables) ^ set(expected))
            for name in sorted(set(actual_tables) & set(expected)):
                if sql.fingerprint(table_copy(name)) != expected[name]:
                    mismatches.append(name)
            acl_matches = sql.fingerprint(ACL_SQL) == manifest["acl"]
            migration_matches = sql.migration() == manifest["migration"]
            extensions_match = sql.extensions() == manifest["extensions"]
            schema_matches = sql.fingerprint(SCHEMA_SQL) == expected_schema
            sequences_match = sequence_states(sql) == manifest["sequences"]
            identity = json.loads(sql.query(IDENTITY_SQL))
            report = verification_report(len(expected), mismatches, acl_matches, migration_matches,
                                         extensions_match, identity, schema_matches, sequences_match)
    write_json(directory / args.report, report)
    print(json.dumps({key: value for key, value in report.items() if key != "mismatched_tables"} |
                     {"mismatch_count": len(mismatches)}, sort_keys=True))
    return 0 if report["preflight_passed"] else 1


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="action", required=True)
    create = sub.add_parser("snapshot")
    create.add_argument("--env-file", required=True, type=Path)
    create.add_argument("--directory", required=True, type=Path)
    create.add_argument("--psql", default="psql")
    create.add_argument("--pg-dump", default="pg_dump")
    check = sub.add_parser("verify")
    check.add_argument("--directory", required=True, type=Path)
    check.add_argument("--container", required=True)
    check.add_argument("--expected-archive-sha256", required=True)
    check.add_argument("--expected-manifest-sha256", required=True)
    check.add_argument("--report", default="verification.json", choices=("verification.json",))
    args = parser.parse_args()
    try:
        if args.action == "snapshot":
            snapshot(args)
            return 0
        return verify(args)
    except LegacyBackupError:
        parser.exit(2, "Legacy v1 backup is outside v2 verification scope; use the historical v1 tool or create a new v2 snapshot.\n")
    except (OSError, ValueError, KeyError, TypeError, RuntimeError, subprocess.SubprocessError):
        parser.exit(2, "Private backup/restore check failed; no raw database diagnostics were printed.\n")


if __name__ == "__main__":
    raise SystemExit(main())

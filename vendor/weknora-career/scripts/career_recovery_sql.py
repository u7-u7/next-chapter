"""Operator-only SQL transaction support; never imported by the application."""
import hashlib
import json
import os
import subprocess
import uuid
from contextlib import contextmanager

from career_backup_verify import private_directory, private_file, target_sql, SCHEMA_SQL


class Session:
    """Keep locks, validation, DDL and rollback on one psql connection.

    The random frame is emitted by psql, not SQL/user data. COPY rows in this
    protocol are JSON records, so a private row cannot become a control frame.
    Database errors go to a private file, never a terminal exception message.
    """
    def __init__(self, command, env, diagnostics):
        fd = os.open(diagnostics, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        self.errors = os.fdopen(fd, "wb")
        try:
            self.process = subprocess.Popen(command, env=env, stdin=subprocess.PIPE,
                                            stdout=subprocess.PIPE, stderr=self.errors)
        except OSError:
            self.errors.close()
            raise
        self.committed = False

    def __enter__(self):
        try:
            self.execute("BEGIN ISOLATION LEVEL REPEATABLE READ;"
                         "SET LOCAL statement_timeout='120s';"
                         "SET LOCAL lock_timeout='5s';SET TIME ZONE 'UTC'")
        except Exception:
            self.__exit__(None, None, None)
            raise
        return self

    def _lines(self, query):
        marker = ("__CAREER_SQL_DONE_" + uuid.uuid4().hex + "__").encode()
        try:
            self.process.stdin.write(query.rstrip("; \n").encode() + b";\n\\echo " + marker + b"\n")
            self.process.stdin.flush()
            while True:
                line = self.process.stdout.readline()
                if not line:
                    raise RuntimeError("Private recovery transaction failed")
                if line.rstrip(b"\r\n") == marker:
                    break
                yield line
        except (OSError, BrokenPipeError):
            raise RuntimeError("Private recovery connection failed") from None

    def execute(self, query):
        result = bytearray()
        for line in self._lines(query):
            result.extend(line)
            if len(result) > 1024 * 1024:
                raise RuntimeError("Unexpected recovery metadata size")
        return bytes(result)

    def fingerprint(self, query):
        digest, rows = hashlib.sha256(), 0
        for line in self._lines(query):
            digest.update(line)
            rows += line.count(b"\n")
        return {"rows": rows, "sha256": digest.hexdigest()}

    def scalar_json(self, query):
        return json.loads(self.execute(query))

    def commit(self):
        self.execute("COMMIT")
        self.committed = True

    def __exit__(self, kind, value, traceback):
        try:
            if not self.committed and self.process.poll() is None:
                try:
                    self.execute("ROLLBACK")
                except RuntimeError:
                    pass  # Closing the backend also rolls back its transaction.
            if not self.process.stdin.closed:
                self.process.stdin.close()
            try:
                self.process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                self.process.terminate()
                self.process.wait(timeout=5)
        finally:
            self.process.stdout.close()
            self.errors.close()


class Journal:
    def __init__(self, path):
        directory = private_directory(path.parent)
        self.path = directory / path.name
        self.fd = os.open(self.path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        # Persist the directory entry before any database commit can occur.
        directory_fd = os.open(directory, os.O_RDONLY)
        try:
            os.fsync(directory_fd)
        finally:
            os.close(directory_fd)

    def append(self, phase, **facts):
        data = (json.dumps({"phase": phase, **facts}, sort_keys=True) + "\n").encode()
        # A partial os.write must not silently truncate the evidence record.
        view = memoryview(data)
        while view:
            count = os.write(self.fd, view)
            if count == 0:
                raise OSError("Recovery journal write failed")
            view = view[count:]
        os.fsync(self.fd)

    def close(self):
        os.close(self.fd)

    @classmethod
    def resume(cls, path):
        private_directory(path.parent)
        private_file(path)
        journal = cls.__new__(cls)
        journal.path = path
        journal.fd = os.open(path, os.O_APPEND | os.O_WRONLY | getattr(os, "O_NOFOLLOW", 0))
        return journal


@contextmanager
def trusted_schema(container, archive, diagnostics):
    """Reparse trusted DDL on the target engine instead of guessing SQL equivalence.

    pg_restore rewrites some CHECK parse trees (array coercions/AND nesting).
    A fresh schema-only database gives the expected normalized definitions. Its
    generated name is never a caller-supplied database, and no data is loaded.
    """
    name = "career_restore_schema_" + uuid.uuid4().hex
    # target_sql also verifies that this is the independently labeled container.
    target_sql(container)
    admin = ["docker", "exec", "-i", container, "sh", "-ec",
             'PGPASSWORD="$POSTGRES_PASSWORD" exec psql -h 127.0.0.1 '
             '-U "$POSTGRES_USER" -d postgres -X -Atq -v ON_ERROR_STOP=1']
    created = False
    fd = os.open(diagnostics, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
    with os.fdopen(fd, "wb") as error:
        try:
            result = subprocess.run(admin, input=('CREATE DATABASE "' + name + '" TEMPLATE template0;').encode(),
                                    stdout=subprocess.DEVNULL, stderr=error, timeout=30)
            if result.returncode:
                raise RuntimeError("Trusted schema database creation failed")
            created = True
            with archive.open("rb") as data:
                result = subprocess.run(["docker", "exec", "-i", container, "sh", "-ec",
                                         'PGPASSWORD="$POSTGRES_PASSWORD" exec pg_restore -h 127.0.0.1 '
                                         '-U "$POSTGRES_USER" -d "$1" --schema-only --single-transaction '
                                         '--exit-on-error --no-owner', "sh", name],
                                        stdin=data, stdout=subprocess.DEVNULL, stderr=error, timeout=120)
            if result.returncode:
                raise RuntimeError("Trusted archive schema normalization failed")
            reference = target_sql(container, name)
            yield reference.fingerprint(SCHEMA_SQL)
        finally:
            if created:
                result = subprocess.run(admin, input=('DROP DATABASE "' + name + '" WITH (FORCE);').encode(),
                                        stdout=subprocess.DEVNULL, stderr=error, timeout=30)
                if result.returncode:
                    raise RuntimeError("Recovery schema database cleanup failed")

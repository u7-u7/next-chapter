#!/bin/bash
set -e

# Get the script directory and project root
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
PROJECT_ROOT="$( cd "$SCRIPT_DIR/.." && pwd )"

# Load .env file if it exists (for development mode)
if [ -f "$PROJECT_ROOT/.env" ]; then
    echo "Loading .env file from $PROJECT_ROOT/.env"
    set -a
    source "$PROJECT_ROOT/.env"
    set +a
fi

# Database connection details (can be overridden by environment variables)
DB_HOST=${DB_HOST:-localhost}
DB_PORT=${DB_PORT:-5432}
DB_USER=${DB_USER:-postgres}
DB_PASSWORD=${DB_PASSWORD:-postgres}
DB_NAME=${DB_NAME:-WeKnora}

# Use versioned migrations directory
MIGRATIONS_DIR="${MIGRATIONS_DIR:-migrations/versioned}"

# Check if migrate tool is installed
if ! command -v migrate &> /dev/null; then
    echo "Error: migrate tool is not installed"
    echo "Install it with: go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@latest"
    exit 1
fi

# Encode settings as data, never by interpolating a password into Python code.
# Keep the existing local sslmode=disable default, but preserve every explicit
# sslmode in a supplied URL (including require/prefer/verify-full).
if ! command -v python3 &> /dev/null; then
    echo "Error: python3 is required to safely encode database settings" >&2
    exit 1
fi
DB_URL="$(DB_URL="${DB_URL:-}" DB_HOST="$DB_HOST" DB_PORT="$DB_PORT" DB_USER="$DB_USER" DB_PASSWORD="$DB_PASSWORD" DB_NAME="$DB_NAME" python3 - <<'PY_URL'
import os
import sys
import urllib.parse

try:
    provided = os.environ["DB_URL"]
    if provided:
        parts = urllib.parse.urlsplit(provided)
        explicit_ssl = any(key == "sslmode" for key, _ in
                           urllib.parse.parse_qsl(parts.query, keep_blank_values=True))
        if explicit_ssl:
            connection = provided
        else:
            query = parts.query + ("&" if parts.query else "") + "sslmode=disable"
            connection = urllib.parse.urlunsplit(parts._replace(query=query))
    else:
        host = os.environ["DB_HOST"]
        if ":" in host and not (host.startswith("[") and host.endswith("]")):
            host = "[" + host + "]"
        user = urllib.parse.quote(os.environ["DB_USER"], safe="")
        password = urllib.parse.quote(os.environ["DB_PASSWORD"], safe="")
        database = urllib.parse.quote(os.environ["DB_NAME"], safe="")
        connection = "postgres://" + user + ":" + password + "@" + host + ":" + os.environ["DB_PORT"] + "/" + database + "?sslmode=disable"
    print(connection)
except Exception:
    print("Error: database connection settings are invalid", file=sys.stderr)
    sys.exit(1)
PY_URL
)"

# golang-migrate's CLI requires -database: the URL remains in its process argv.
# Do not echo it or its credentials; this wrapper is not a secret-argv boundary.

# Native diagnostics can contain a Go-escaped URL or credentials. Capture them
# in memory only: neither successful mutations nor failures replay raw output.
run_migrate() {
    local operation="$1"
    shift
    local output exit_code
    if output="$(migrate "$@" 2>&1)"; then
        if [ "$operation" = "version" ]; then
            local migration_version_pattern='^(0|[1-9][0-9]*)( \(dirty\))?$'
            if [[ "$output" =~ $migration_version_pattern ]]; then
                printf '%s\n' "$output"
            else
                echo "Error: migration version returned unexpected output; details suppressed" >&2
                return 1
            fi
        fi
    else
        exit_code=$?
        echo "Error: migration $operation failed (exit $exit_code); details suppressed" >&2
        return "$exit_code"
    fi
}

# Execute migration based on command
case "$1" in
    up)
        echo "Running migrations up..."
        run_migrate up -path "${MIGRATIONS_DIR}" -database "${DB_URL}" up
        ;;
    down)
        echo "Running migrations down..."
        echo "This requests rollback of ALL migrations. The tool may require y/N confirmation on stdin; this script does not answer automatically."
        run_migrate down -path "${MIGRATIONS_DIR}" -database "${DB_URL}" down
        ;;
    create)
        if [ -z "$2" ]; then
            echo "Error: Migration name is required"
            echo "Usage: $0 create <migration_name>"
            exit 1
        fi
        echo "Creating migration files..."
        run_migrate create create -ext sql -dir "${MIGRATIONS_DIR}" -seq -- "$2"
        echo "Created:"
        echo "  - ${MIGRATIONS_DIR}/$(ls -t -- "${MIGRATIONS_DIR}" | head -1)"
        echo "  - ${MIGRATIONS_DIR}/$(ls -t -- "${MIGRATIONS_DIR}" | head -2 | tail -1)"
        ;;
    version)
        echo "Checking current migration version..."
        run_migrate version -path "${MIGRATIONS_DIR}" -database "${DB_URL}" version
        ;;
    force)
        if [ -z "$2" ]; then
            echo "Error: Version number is required"
            echo "Usage: $0 force <version>"
            echo "Note: Use -1 to reset to no version (allows re-running all migrations)"
            exit 1
        fi
        VERSION="$2"
        echo "Forcing migration version..."
        # Preserve negative-version parsing without interpolating command text.
        run_migrate force -path "${MIGRATIONS_DIR}" -database "${DB_URL}" force -- "$VERSION"
        ;;
    goto)
        if [ -z "$2" ]; then
            echo "Error: Version number is required"
            echo "Usage: $0 goto <version>"
            exit 1
        fi
        echo "Migrating to requested version..."
        run_migrate goto -path "${MIGRATIONS_DIR}" -database "${DB_URL}" goto -- "$2"
        ;;
    *)
        echo "Usage: $0 {up|down|create <migration_name>|version|force <version>|goto <version>}"
        exit 1
        ;;
esac

echo "Migration tool exited successfully; use version to verify the actual database state."

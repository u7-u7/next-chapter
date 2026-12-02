# Read-only Career CI; publishing automation remains disabled

`career-frontend.yml` checks ordinary pull requests changing `frontend/**` or
the workflow. It installs the committed npm lockfile, runs the complete frontend
typecheck, Career workflow/component regressions, theme regressions and a
production asset build. Each check still runs after another check fails if
installation succeeded and the run was not canceled. Any failed check fails
the job; failed installation does not run checks against partial dependencies.

The job uses standard GitHub-hosted Ubuntu, exact Node 24.22.2 and SHA-pinned
GitHub-owned actions, read-only contents permission, no persisted checkout
credentials and no secrets. One job runs sequentially with a 30-minute timeout;
new PR commits cancel obsolete runs. There is no dependency cache or artifact
upload. npm dependency install scripts and PR build code execute on the ephemeral
runner; this is not an offline or code-execution-free check.

`career-backend.yml` checks Go, migration, native parser and acceptance-script
changes. One standard Ubuntu job uses the committed Go version, Python 3.12,
uv 0.13.6 and the frozen native parser lockfile including its `career-test`
dependency group for synthetic PDF fixtures. It starts an isolated PostgreSQL
17.11 service containing only synthetic test fixtures and runs
`bash scripts/verify_career.sh`. The script requires a database DSN and native
Python interpreter so absent dependencies cannot silently skip integration
coverage. Complete Career domain/model/adapter packages, Career-prefixed
application regressions, same-scope vet and Python privacy regressions run
serially. The job has a 45-minute timeout and uses SHA-pinned GitHub-owned
actions, read-only permissions, no persisted credentials, shared cache or
artifacts. The public PostgreSQL password is only an ephemeral fixture, never
a production credential. Dependency installation and test code execute on the
ephemeral runner.

No scheduled, push, pull_request_target, workflow_run, deployment, package,
container-image or Release workflow is enabled. Building assets does not publish
them. The inherited publishing workflows and scheduled Dependabot configuration
remain omitted; upstream history is retained. No repository security settings or
branch-protection rules are changed by these files.

Only actual run results for the checked-out SHA establish validation status.
Neither workflow proves clean Docker/Compose startup, real Redis, browser/JWT
E2E, private RAG/OpenViking or live-provider quality. A PostgreSQL service
container is not full application deployment acceptance. Path-filtered checks
should not be made required without reviewing skipped-PR behavior.

`career-runtime.yml` builds the separate unprivileged private-reader image from
fixed Python/uv image identifiers and the frozen parser lockfile. It generates
synthetic credentials outside the checkout, validates Compose without printing
resolved secrets, and starts only the Linux loopback parser. Standard-library
probes verify authenticated protocol readiness, incorrect-credential refusal,
real synthetic PDF text/page positions and DOCX text. Word block reconstruction
is separately tested through the Go adapter and application; the raw reader
need not provide Word blocks. This bounded 40-minute job has no publication,
deployment or real model calls. It does not prove full application Docker,
browser/JWT, original-layout export or live quality acceptance.

# Dashboard metrics and read-only capability status

This contract covers owner-scoped dashboard counts and the settings page. Model sending still requires the corresponding workflow disclosure and explicit consent.

## Dashboard

`GET /api/v1/career/dashboard` keeps its existing response fields. All figures describe the current authenticated tenant and subject only. Membership is checked at read time; tenant administrators gain no access to another user's records.

- `profile_exists`: whether a private profile exists.
- `goal_count`: existing private goals, across all states.
- `active_goal_count`: goals with the `active` state.
- `resume_count`: private resume document records, not versions, JD documents or successfully parsed files.
- `application_count`: existing manually entered application records, across all stages. This is not a count of applications verified as sent to employers.
- `completed_interview_count`: private simulation sessions with status `ended`. Cancelled or active sessions do not count. Ending a simulation does not establish assessment quality, completion of an employer interview or mastery of a skill.
- `learning_checkin_count`: unrevoked `progress` and `complete` self-reported check-in events in each existing roadmap's current snapshot. Old revisions are not counted again. Deleting a roadmap removes its contribution. This is not a count of days, streaks, tasks mastered or verified learning outcomes.

For optional workflow metrics, `null` means their required schema is unavailable; a genuine empty result is `0`. Broken queries are errors, not silent zero/null fallbacks. Responses must not combine data from another user or tenant. The browser clears prior data on a new read or scope change and ignores stale responses.

## Settings page

The `/career/settings` page contains separate persistent personal editors and read-only deployment panels. Personal model choice, privacy and daily budget are saved independently from model keys and original-source retention. See [preferences](PERSONAL_PREFERENCES_AND_BUDGET.md), [personal keys](PRIVATE_MODEL_CREDENTIALS.md), and [source retention](SOURCE_RETENTION_ACCEPTANCE_2026_11_15.md).

- `/career/capabilities` supplies module and architecture declarations.
- `/career/extraction-capabilities` reports parser configuration and may perform a bounded readiness probe.
- `/career/generation-capabilities` reports approved composition model availability.
- `/career/interview-generation-capabilities` reports available interview models.
- `/career/knowledge/research/capabilities` reports research availability with its own model allowlist and private retrieval requirements.

Each read independently reports loading, failure, or availability. Refresh does not submit document processing, create a generation run, send a provider request or update preferences. Model descriptors and destinations are rendered as plain text. Personal keys are entered in the separate encrypted credential editor.

Research models with ready declared capabilities can be saved as the personal default. A new research form prefills that default only if the research service currently returns the model. An explicit selection, including clearing the field, and any previously opened session take precedence. The form still needs an explicit question, sources, preview and consent to send.

## Verification gates

Repository tests must cover actual PostgreSQL counts, scope isolation, zero/null distinction, deletion, revocation, current-snapshot selection and query failure. Frontend tests must cover real client reads with controlled responses, loading/partial failure/empty states, retry and stale/scope-change handling. Controlled component tests are not logged-in browser end-to-end validation.

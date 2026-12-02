# Career D1 frontend design contract

This is an authenticated extension to WeKnora, not a replacement for its native workspace.

## UI specification (before feature implementation)
- Chinese SaaS workbench: 236px grouped sidebar, 72px top bar, 1180px content max-width, 24px card gaps.
- Native WeKnora theme preference and TDesign components; neutral paper surfaces, indigo primary, cyan accents, native `--app-radius-*` radii and `--app-text-*` type tokens. Dark mode uses the existing `theme-mode` attribute.
- Fifteen routes share a breadcrumb, D1 foundation badge and explicit feature-status labels. Dashboard/profile are persistence foundations; the other thirteen surfaces are planned prototypes, not working business workflows.
- At <=900px sidebar becomes a keyboard-operable disclosure; <=600px cards and forms use one column. Visible focus rings, semantic navigation, field labels, live feedback and confirmation before deletion.
- Profile/goals: GET loading, real empty state, error/retry, optimistic revisions, no business-write retries (native same-scope 401 refresh remains), validation before mutation, cancel resets draft, dirty-navigation warning. Pending writes cannot be dismissed as if cancelled.
- Dashboard: only persisted profile/goals data; `null` metrics read “待接入”. Never generate activity, charts or scores.
- Planned routes show process steps, prerequisites and acceptance boundaries. Prototype controls are disabled and never issue fake successful requests. No model calls in D1.

## Client identity transitions
- Personal views snapshot the authenticated user and effective workspace. JWT claims are decoded only as a client-intent consistency signal, never as authorization.
- Own-tab auth-store changes, cross-tab storage transitions, focus/resume, every API action, final transport headers, responses and 401 replay are checked. Same-scope token rotation remains supported.
- A scope change clears/hides personal data and drafts, dismisses dialogs, aborts reads and latches the Career shell closed until an explicit full reload. Already-dispatched writes may finish in the original scope; the notice does not falsely claim cancellation.
- `utils/request.ts` has an optional context assertion and optional delete config; all non-Career callers retain native behavior.

## Verification boundary
Focused controller/component tests use synthetic API responses solely inside tests. They are not backend persistence or authenticated browser E2E evidence. Verify full app type-check/build separately; browser QA must cover desktop/mobile/light/dark, keyboard, save-error retry, delete cancel and navigation interruptions.

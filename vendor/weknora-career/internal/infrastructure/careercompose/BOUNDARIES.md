# Explicit composition boundary contract

This package only arranges source-backed structured material. It is not an authenticated service, model invocation, fact verifier, persistence layer, original-document exporter, or permission to send private material to a provider.

`Prepare(resume, job)` deliberately returns `ErrNoEligible`. A confirmed claim does not prove that its generated `group_id` contains its entire employer/project context: literal parser bullets have separate groups.

Use `PrepareWithBlocks(resume, job, BoundaryReview)` only after an actual user review of full source context. The authenticated application must persist that review bound to exact resume/JD IDs, revisions, and basis pins. Never manufacture `Confirmed` or `Movable` from claim status or accept a model's assertion as human review. This pure function validates structure and binding, not the identity or sincerity of the reviewer.

Blocks must be a complete, ordered, nonoverlapping partition of original contiguous group IDs. A block has its own ID. Each explicitly movable block must also have explicit boundary confirmation and all its claims confirmed. Preserve titles, employer, role, dates, negation and qualifications within the same block. User confirmation is not proof of factual truth or semantic completeness. Unknown identity/contact kinds/fields cannot be movable. The actual v0.4 schema does not have dedicated contact/identity kinds; personal details can still occur inside arbitrary text. Boundary confirmation is not provider/transmission consent.

Nonmovable blocks stay in their original positions and are excluded from `ModelInput`. They may retain proposed/rejected source claims, but `Preview.CanConfirm` is false while any retained claim is not confirmed. This does not silently omit rejected facts or authorize an export. At least one movable block and one confirmed JD requirement are needed. Accepting only one movable suggestion may have no visible effect: accepted blocks are reordered only among accepted slots, while pending/rejected/locked slots remain fixed.

For the existing ID-only wire format, `group_order`, `group_id` and output `Group.ID` now refer to explicit **block IDs**, not original structure group IDs. `Group.Members` preserve every original claim and its original `GroupID` in order, including source/manual provenance. Mixed-kind blocks use `reviewed_block`. JD links are unverified relevance suggestions, never match scores or evidence of qualification.

Before saving, the caller must independently enforce current membership, personal ownership, exact pinned-source lifecycle, authenticated boundary review, CAS and idempotency. Before provider calls it must enforce separate sending permission, input minimization, supported text-only transport, safe error mapping and no payload tracing. No HTTP exposure is added here.

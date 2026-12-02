# Evidence coverage arithmetic — not a completed matching module

`Evaluate` is the deterministic core for a future reviewed JD/resume comparison. It currently has **no HTTP route, persistence, automatic semantic matching, model call or UI**. It must not be exposed directly to unvalidated request data or described as a hiring prediction.

The caller must load exact owned immutable JD/resume structured revisions, recheck membership and source liveness, resolve every referenced claim, require confirmed claims and explicitly distinguish literal source text from manual self-report. A bare evidence ID is not proof that it supports a requirement. The current helper cannot perform any of those authorization/entailment checks.

For each requirement, the reviewer supplies weight1–5 and one decision:

- Supported:1×weight, requires a nonempty validated evidence mapping.
- Partial:0.5×weight, requires evidence plus a domain-level explanation of the missing part.
- Gap:0; an explicit reviewed gap, not automatically inferred from missing information.
- Unknown: unresolved [0,1]×weight. Missing assessment is unknown, never silently a gap.

The lower bound includes only supported/partial contribution; the upper bound adds unresolved weight. Those bounds are arithmetic under this declared rubric, **not confidence intervals, objective skill accuracy or interview/hiring probabilities**. The denominator always includes every selected requirement; unknowns are not removed to inflate the score. If none has been assessed, the score is null and the UI must show “待核对”, not “0%匹配”. Requirement order, weights, half-unit contributions and totals make results independently recomputable. Display score and weighted assessed fraction round half-up to one basis point (0.01 percentage point); strict lower/upper bounds round outward (floor/ceiling). With no unknown weight, UI displays the single rounded score rather than pretending a one-basis-point display-rounding difference is unresolved knowledge. `AssessedBasisPoints` is weighted completion, not `AssessedCount / RequirementCount`.

Default weighting, rubric explanation, manual/LLM recommendation provenance, protected-attribute exclusions, immutable version bindings, explanations, persistence/CAS/deletion and UI still need a dedicated API contract and end-to-end implementation. Pure math tests do not complete D3 or prove semantic evidence correctness.

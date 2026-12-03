# Capability Rules — <capability-id>

## Scope & State Transitions

Describe the business scope, lifecycle states (e.g. active, future-effective, expired, suspended, soft-deleted), and valid transitions covered by this capability.

## Decision Table

| Scenario ID | Trigger Conditions | Expected Behavior / To Confirm | Source / Q-ID |
| --- | --- | --- | --- |
| `active-default` | `channel=*`, `subject_state=active` | Describe the expected behavior for active subjects. | `docs/example-spec.md` |
| `future-pending` | `channel=*`, `subject_state=future` | Describe whether future-effective records grant eligibility or block cleanup, or link an open `Q-ID`. | `docs/example-spec.md` |
| `soft-deleted-subject` | `channel=*`, `subject_state=soft_deleted` | Describe how cleanup, lock, or read paths behave for soft-deleted subjects. | `docs/example-spec.md` |

## Boundaries & Exceptions

- **Time & precision boundaries:** Time zones, short months, inclusive/exclusive cutoffs, DDL column precision (`DATETIME` vs `DATETIME(3)`), and serialization round-trips.
- **Concurrency & transaction lock order:** Required cross-table lock ordering, primary-key pre-locking, and post-lock set verification/retry rules.
- **Error, degradation & early-return paths:** Expected fallback behavior when batch lookups fail or return empty sets, keeping partitioning consistent with the happy path.
- **Soft-delete & symmetric flow invariants:** Ensure symmetric flows (e.g. immediate vs delayed cancel) treat soft-deleted or archived entities consistently.

## Cross-Capability Constraints

- List interacting capabilities and shared data contracts that constrain or depend on these rules.

## Sources & Unknowns

- Authoritative sources (`written` or `oral_recorded`): cite doc, PR, issue, Q-ID, or verified code revision.
- Unknowns / `undefined` scenarios: explain why any scenario is intentionally left `undefined` or link to its open `Q-ID`.
- Optional `verified_against`: record `{repository_id, revision, verified_on}` in `rules.meta.json` once verified against code.

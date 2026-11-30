# Capability Rules — <capability-id>

## Scope & State Transitions

Describe the business scope, lifecycle states, and valid transitions covered by this capability.

## Decision Table

| Scenario ID | Trigger Conditions | Expected Behavior / To Confirm | Source / Q-ID |
| --- | --- | --- | --- |
| `default-case` | `channel=*` | Describe the expected behavior or what remains to be confirmed. | `docs/example-spec.md` |

## Boundaries & Exceptions

- Document boundary conditions (e.g. time zones, short months, rounding, retries, idempotency) and exception handling.

## Cross-Capability Constraints

- List interacting capabilities and shared data contracts that constrain or depend on these rules.

## Sources & Unknowns

- Authoritative sources (`written` or `oral_recorded`): cite doc, PR, issue, Q-ID, or verified code revision.
- Unknowns / `undefined` scenarios: explain why any scenario is intentionally left `undefined` or link to its open `Q-ID`.
- Optional `verified_against`: record `{repository_id, revision, verified_on}` in `rules.meta.json` once verified against code.

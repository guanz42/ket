# KET — {{project}}

KET method version {{version}}

## Skills

- [Knowledge Skill](knowledge/SKILL.md) covers provenance-backed drafting, rule/contract/ADR maintenance, writeback and task closure checks, `ket validate`, `ket doctor`, and `ket stale`.
- [Development Skill](development/SKILL.md) covers task context, fast Q-ID lookup/creation, interim assumptions with PR references, recording answers and verifying implementation, and handoff to closure.
- [Review Skill](review/SKILL.md) covers pre-review checks via `ket context`, `ket validate --as-of`, `ket scan`, and `ket impact`, structured review reporting, `ai_draft` marking, and action ownership.

## Object Templates

Instantiate new knowledge objects from `knowledge/templates/`:

- Capability rules: `knowledge/templates/rules/rules.md` and `knowledge/templates/rules/rules.meta.json`
- Open question: `knowledge/templates/question/Q-000.md` and `knowledge/templates/question/Q-000.meta.json`
- Decision record (ADR): `knowledge/templates/decision/ADR-001.md` and `knowledge/templates/decision/ADR-001.meta.json`
- Data contract (`data_table`): `knowledge/templates/contract/contract-id.md` and `knowledge/templates/contract/contract-id.meta.json`
- Task: `knowledge/templates/task/00-index.md`, `knowledge/templates/task/00-knowledge-changes.md`, and `knowledge/templates/task/iteration.json`

Use the project configuration in `ket.json` to locate managed directories, declared capabilities, repositories, impact rules, scan sources, and staleness settings.

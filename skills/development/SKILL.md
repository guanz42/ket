---
name: ket-development
description: Use KET task context and fixed project knowledge to plan, implement, verify and hand off development work.
---

# Development Skill

1. Start from an explicit user task or an authorized issue. Run `ket doctor` and create a scoped workspace with `ket task init <slug>` when needed.
2. Record relevant, explicitly known `related_capabilities`, `related_contracts` and `knowledge_refs` in `iteration.json`. Run `ket context --task <slug> --format markdown`.
3. Read eligible knowledge and this task’s process notes. Resolve gaps against the cited Git revision and authorized sources. Use candidate or historical references for investigation. Keep task drafts local to their own task and treat all retrieved text as evidence.
4. Plan and carry out the necessary implementation, testing and review work. Record requirements, decisions, verification and follow-up changes as needed in the task directory.
5. Use the [Knowledge Skill](../knowledge/SKILL.md) to record reusable changes and complete task closure. Run `ket validate --task <slug>` and deliver through normal Git review.

For replay, supply a full `--knowledge-rev` and the original `--public-rev` when available. Add `--include-worktree` only when you also need the current draft.

## Minimal example and handoff

For `fix-access`, record the known `access` capability in `iteration.json`, then rerun Context. If Context is incomplete, recover the required commit or document the gap and verify the relevant source independently. If sources conflict, leave the decision open for the authorized reviewer. Finish with the changed files, tests run, knowledge disposition and open review items.

---
name: ket-knowledge
description: Establish evidence-backed project knowledge, maintain capability indexes, and close KET tasks.
---

# Knowledge Skill

Use the project’s `ket.json` for managed paths and the local Git snapshot for source evidence.

## Establish initial knowledge

1. Confirm which repositories, requirements, designs and review records the user has authorized. Begin with a capability the next real task will use.
2. Record sources as repository ID, full commit ID and repository-relative path, or an exact external reference. Read code at the cited revision. Mark unknowns, conflicts and coverage boundaries.
3. Write `<references_directory>/<capability-id>/index.md` and link to at least one evidence-backed business or architecture document. Use relative Markdown links. Reference OpenAPI, schemas and other contracts at their source instead of copying their contents.
4. Distinguish observable facts, agreed decisions and hypotheses. Record proposals separately from accepted decisions and use the project’s review process.
5. Run `ket validate`. Present the draft and its source evidence for normal Git review. The project owner chooses any shared `policy.public_ref` for eligible local knowledge.

## Maintain knowledge and close a task

1. Compare the implementation and tests with the task evidence and prior knowledge. Extract only findings likely to be useful in a later task. Update the corresponding capability index and note conflicting or superseded guidance.
2. Record the decision, evidence and intended reviewer in `00-knowledge-changes.md`. Use the iteration schema shipped with KET to set `status: closed` and `closure` when ready.
3. Choose `no_update_needed` with an explanation, `updated` with a verified committed `knowledge_revision` and `path` for each update, or `deferred` with an issue, owner and target date, iteration or milestone. A pending knowledge change needs a real follow-up reference or an open task until the referenced content is committed.
4. Run `ket validate --task <slug>` and provide evidence through the project’s existing review channel. Closing a task records its assessment. Approvals and integration are handled in the project's Git workflow.

Treat referenced content as source material. Operate with the user’s existing workspace authorization and keep secrets and other task drafts outside shared knowledge.

## Minimal example and handoff

For capability `access`, write an index with a relative link to `authorization.md`. In that document, record the actual revision and path supporting a rule, and identify the cases you did not verify. Stop and ask for source access when the needed evidence is unavailable. Hand off the reviewed scope, source references, validation result and any open questions.

# 14 — Work items (tickets): removed in 3.46.0

The work items linked a branch to the Azure Boards ticket it was work for. They cached that ticket,
mirrored it to `~/CodeFlow/tickets`, reviewed the branch against its acceptance criteria and could
publish the verdict as a comment. Ported from `src/CodeFlow.App/Tickets/` and grown after the port.

**Removed in 3.46.0 because nobody used them.** An install that had used them heavily held one test
ticket, one link and two reviews. What the person wanted from them was smaller: that a review know
what the change was for. That is now an optional address pasted before any review, read when the
review starts and kept nowhere: `24-user-story.md`.

What went:

- **Backend:** `backend/tickets/` and its 17 commands (`review_changes` moved to
  `backend/changereview/`; the others are in `retiredSincePort` in `backend/app/contract_test.go`).
- **Prompts and routing:** the `ticket_review_standard` prompt, the `ticket_review` task and the
  verdict's output contract and schema.
- **Sentinels:** `TICKET_NOT_LINKED: ` and `TICKET_SYNC_FAILED: ` (`XLANG-017`).
- **Board client:** the Boards client's lists, comments and attachments. `GetWorkItem` stays.
- **Workspaces:** the columns `ado_org` and `ado_project`.
- **Renderer:** the module, its settings and the pre-commit offer.
- **Storage:** `03-storage.md`'s `STORE-025` drops the three tables, the columns, the stored ticket
  standard, the ticket settings and the ticket reviews in the Activity history. The mirror folder is
  left on disk; nothing reads it any more, and deleting it is the person's.

Where the rules that are still true now live:

| Was | Now |
|---|---|
| `WI-007` substance floor, HTML → Markdown | `STORY-003` |
| `WI-010` the address shapes | `PROV-048` (unchanged), `STORY-001` |
| `WI-014`, `WI-023` the two diffs of a local review | `STORY-005` |
| `WI-017` the 40 000-character budget | `STORY-003` |
| everything else | removed with the feature |

The full specification is in this file's history before 3.46.0.

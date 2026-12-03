---
name: new-command
description: Add one backend command to CodeFlow — handler, registration, the renderer's wrapper, the contract list, the spec row and the tests. Use whenever a feature needs a new command name, or a ported command's behaviour must be matched against its 2.x original.
---

# Adding one command

The port is finished: `portedCommandCount` (246) is closed history. A command added now belongs to a
feature this repository grew, so it has no C# original. Doing the steps the same way every time is
what keeps the wire contract intact.

## Before writing anything

1. **Find the owning document** in `docs/business-rules/`. A new feature gets its own document
   (the next free number); an existing feature's command goes in that feature's document. Read its rules.
2. **Check the markers it touches** in `docs/business-rules/90-ambiguities.md` and `91-known-bugs.md`.
   They govern *ported* behaviour only: an `AMBIGUOUS-*` is not resolved here and a `BUG-*` is
   preserved on purpose. A command with no C# original is not bound by them.
3. **Read the renderer's wrapper** in `frontend/src/lib/ipc/commands.ts` (or `apiCommands.ts`). It
   declares the exact parameter names and the exact result type. The renderer is authoritative for
   both; the specification's prose is not always in step with it. A new command: write the wrapper
   first, so the contract test sees the call.
4. **Look for test vectors**: `docs/business-rules/test-vectors/*.vectors.json`. If the command has
   any, they are the test — language-neutral, consumed by the Go test exactly as the xUnit test did.

## The handler

In `backend/<feature>/commands.go`:

```go
r.Add("list_branches", func(ctx context.Context, p bridge.Params) (any, error) {
    repoPath, err := bridge.Arg[string](p, "repoPath")   // the renderer's spelling, camelCase
    if err != nil {
        return nil, err
    }
    return listBranches(ctx, repoPath)
})
```

Four things to check every time:

- **Parameter names are the renderer's**, character for character. A typo produces
  `missing required parameter 'repoPath'` at runtime and nothing at build time.
- **The result's struct tags are `snake_case`**, unless the command is in one of the camelCase
  groups (`.claude/rules/go.md` lists them).
- **Slices are built with `make([]T, 0, n)`.** Never `var s []T` — a nil slice marshals as `null`
  and crashes the panel that maps over it.
- **A sentinel-bearing error is returned unwrapped.** Translate the typed error at this boundary,
  never at the throw site.

## Registration

The feature's `Register(r *bridge.Registry, deps Deps)` adds it. If the package is new, wire it into
`app.BuildRegistry` — `main.go` is composition only and never grows a command.

## The contract list

Add the command's name to `newSincePort` in `backend/app/contract_test.go`, with a comment naming the
document that specifies it. That test re-derives every name the renderer calls and fails on drift in
either direction (called but unregistered, registered but never called); `portedCommandCount` never moves.

## Tests

- Table-driven, named subtests, `-race`.
- Add a wire-shape golden for any new response type, and run it through
  `jsonwire.AssertNoNilSlices`.
- If the command can produce a sentinel, assert it survives at position 0 through `Service.Invoke`.
- Matching a 2.x behaviour (only when the command is a port): the xUnit class is listed in
  `docs/verbatim/test-inventory.md`.

## The specification

Changed behaviour → update the owning document in the same change. A Go implementation path that
differs from the C# one (the `git` CLI instead of libgit2, RE2 instead of .NET regex) is a
`DIVERGENCE-*` with the next free letter in that document's ledger — never a reused id.

## Finish

`task check` (or `wails3 task check` where `task` is not installed), and report the real result.

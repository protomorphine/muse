---
title: 'Read letter content over FUSE'
type: 'feature'
ticket: ''
created: '2026-10-12'
status: 'built'
baseline_revision: 'c552f06a27cb99a5ad430421406ca3f5ec89be05'
route: 'full'
route_source: 'auto'
risk: 'medium'
review: 'quick'
review_source: 'pinned'
lenses_ran: ['quick']
review_loop_iteration: 0
context: []
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Problem:** muse lists mailboxes and letters, but a letter file has no read path: `letterNode` implements only `Getattr`, and `cat` on any `.eml` fails. The roadmap in README.md names this the top missing feature.

**Approach:** Give `letterNode` a real `read()` by fetching the message source from IMAP by UID and serving it as bytes, wired through the existing layers (vfs → EmailService → LettersRepository → go-imap). Attachments stay out of scope.

**Decisions:** Reading is a pure view — the body is fetched with `BODY.PEEK[]`, so the server never sets `\Seen` and the unread counters stay put (Q1). No body cache: nothing is memoized across opens; one open performs one fetch and holds those bytes in its file handle until release, so `less` does not re-download per read (Q2). Capping/LRU caching of bodies is a separate task. A letter file is the raw message source, attachment bytes included — no MIME parsing, no part selection, no size recomputation, no file renaming; text-only rendering lives in the deferred attachments task (Q3).

## Boundaries & Constraints

**Always:**
- Keep the layering: `internal/vfs` calls `mail.EmailService` only; `mail` owns interfaces and models; `internal/storage` is the only IMAP caller.
- `read()` must return bytes identical to what the IMAP server reports for the whole message.
- Follow repo style: `const op = "..."` + `fmt.Errorf("%s: ...: %v")` in storage, `slog.Error` + `log.Op`/`log.Err` in vfs, errno chosen by the node.
- Leave `Getattr` reporting RFC822 size, mtime and mode 0440.

**Never:**
- No attachment handling: no per-part nodes, no MIME decoding/rewriting, no `multipart` navigation (next task).
- No sending, no flag mutation, no connection pooling/reconnect, no config format change.
- No store of message bodies in `internal/storage/cache` — bodies are not cached across opens in this task.
- Do not fix unrelated defects found along the way (e.g. `di.go` `MailboxesRepoCache` memoizes into `c.mailboxesRepo`; `st_ino` collides for equal UIDs in different mailboxes) — report, do not touch.

## I/O & Edge-Case Matrix

| Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----------|--------------|---------------------------|----------------|
| `cat letter.eml` | valid mailbox + UID | full message source, byte-identical | — |
| `head`/`tail`/`less` | read with offset, `dest` smaller than body | exactly `len(dest)` bytes from clamped offset | — |
| read past EOF | offset ≥ body length | 0 bytes returned (clean EOF) | — |
| IMAP fetch fails | server error / dropped conn | read fails, muse stays mounted, error logged with op | `EBADMSG` (matches `mailbox.go`/`page.go`) |
| UID gone | message deleted server-side after listing | read fails, no empty file served | `ENODATA` |
| body empty | server returns no section bytes | 0-length read result | — |

</frozen-after-approval>

## Code Map

- `internal/vfs/letter.go` — `letterNode{letter mail.LetterSummary}`, `Getattr` only; a commented-out `fs.NodeReader` stub is already here. This is where Open+Read land.
- `internal/vfs/page.go` — `lettersPage.Lookup` constructs `&letterNode{letter: letter}` and holds `lp.mailbox` (name) and `lp.ms`; UID alone is not enough to fetch, so the mailbox name must be injected here. `Readdir` sets `Ino: uint64(letter.ID())`.
- `internal/mail/repository.go` — `LettersRepository` has only `List(mailbox string, skip, take uint32) ([]LetterSummary, error)`; a body method goes here.
- `internal/mail/service.go` — `EmailService` facade; `List` validates empty mailbox and wraps with `%e`. Mirror it.
- `internal/mail/models.go` — `LetterSummary` (unexported fields + `NewSummary`, accessor per field); `ID()` returns the IMAP UID, `Size()` the RFC822 size.
- `internal/storage/lettersRepo.go` — IMAP impl: `client.Select(mailbox,nil).Wait()` then `client.Fetch(seqSet, &imap.FetchOptions{...}).Collect()`, `toLetter(msg)`. go-imap beta.8: `Client.Fetch(imap.NumSet, *imap.FetchOptions)` sends `UID FETCH` automatically when the set is an `imap.UIDSet` (`var s imap.UIDSet; s.AddNum(imap.UID(uid))`). Whole-message section = `&imap.FetchItemBodySection{Specifier: imap.PartSpecifierNone, Peek: true}` (emits `BODY.PEEK[]`); bytes via `msg.FindBodySection(section)` (matching ignores `Peek`). `FetchCommand.Collect()` buffers content in RAM.
- `internal/storage/cache/lettersRepo.go` — RWMutex + `cacheKey` double-checked decorator; reference shape for caching, **not touched in this task** (bodies are not cached across opens).
- `internal/app/di.go` — lazy container: `LettersRepo` → `LettersRepoCache` → `MailService` → `Mailbox`. No new wiring needed if the body method joins the existing `LettersRepository` interface; no new constructor.
- go-fuse v2.11.0 facts: `rawBridge.Open` returns ENOTSUP unless the node implements `fs.NodeOpener` (`Open(ctx, flags) (fh, fuseFlags, errno)`); `rawBridge.Read` prefers `fs.NodeReader.Read(ctx, fh, dest, off)`; return `fuse.ReadResultData(slice)`; `fs/mem.go` `MemRegularFile` is the reference read-only pattern (clamps `off`, slices to `len(dest)`, `FOPEN_KEEP_CACHE`).
- No `*_test.go`, no Makefile, no CI, no lint config anywhere in the repo — first tests ship with this change.

## Tasks & Acceptance

**Execution:**
- [x] `internal/mail/repository.go` + `internal/mail/service.go` -- add one body-retrieval method to `LettersRepository` and expose it on `EmailService` with the existing validation/wrapping style -- keeps domain as the seam between vfs and IMAP.
- [x] `internal/storage/lettersRepo.go` -- implement it: Select, `UID FETCH` of the whole-message section with `Peek: true`, return the section bytes; treat "no message returned" and "section missing" as a distinguishable not-found error (a sentinel in `internal/mail`), not as an empty body -- one message, one command, and the vfs layer can pick the right errno.
- [x] `internal/vfs/letter.go` -- add `mailbox string` + service reference to `letterNode`; implement `NodeOpener` returning a file handle that owns the fetched bytes (fetch on open, drop on `Release`) and `NodeReader` slicing that handle with offset/EOF clamping; map not-found to `ENODATA` and other failures to `EBADMSG`, logged with `log.Op`/`log.Err` -- makes `cat` work, one fetch per open, no over-reading.
- [x] `internal/vfs/page.go` -- pass the mailbox name and `lp.ms` into `letterNode` in `Lookup` -- the node needs both to fetch.
- [x] `internal/vfs/letter_test.go` (new) -- table tests over a fake in-memory repository for the I/O matrix rows (happy, offset, past-EOF, not-found, fetch error, empty) -- locks the read semantics without a live IMAP server.
- [x] `README.md` -- flip the "Read letter content" row to ✅, update "What you cannot do yet" and the Roadmap so attachments stay the next task, and state the three decisions: `\Seen` untouched, whole message served including attachment bytes, no body cache across opens -- the docs currently promise the opposite.

**Acceptance Criteria:**
- Given muse mounted with a real mailbox, when `cat` on any listed `.eml` and the same message fetched by an IMAP client, then both byte sequences match.
- Given the same file, when `head -c 100` or a full `dd` copy is taken, then each returns the expected slice of the same source and the copy is byte-identical to `cat`.
- Given a repository that fails, when a letter is read, then the read fails with an errno, muse stays mounted, and the log line names the op.
- Given `go test ./...`, when the suite runs, then the new read-path tests pass and no existing behavior changes.

## Implementation Notes

Executed as planned, with four recorded deviations:

- `EmailService` method is `Body(mailbox, uid)`, mirroring the repository verb instead of the planned `LetterBody`.
- The service wraps the repository error with `%w`, not the `%e` used by `List`. `%e` destroys the chain and `ENODATA` mapping in vfs could not work; `%v`/`%w` is what the storage layer already uses.
- `internal/storage/cache/lettersRepo.go` gained a pass-through `Body` — required to satisfy the widened interface. It caches nothing, honoring the "no body cache" decision.
- `imap.UIDSet` is passed to `Fetch` by value: `imapwire.NumSetKind` switches on the value type.

`Open` deliberately returns no `fuse.FOPEN_KEEP_CACHE` — the bytes live only in the handle, so the kernel cache must not outlive it.

Left alone as out of scope: `Open` does not reject write flags (there is no `NodeWriter`, so a write attempt fails with `ENOTSUPP` later); `di.go` `MailboxesRepoCache`; `st_ino` collision across mailboxes; `app.Run()` never closes the IMAP connection.

**Known gap after review:** the NIL-body branch in `internal/storage.lettersRepo.Body` is exercised only through the vfs fake, because the repository needs a live IMAP server. A storage-level test needs an `imapserver` fixture, which this suite does not have.

**Verification.** `go build ./...`, `go vet ./...`, `go test -race -count=1 ./...` (29 cases in `internal/vfs`, including two through a real FUSE mount) green. Live re-check on mail.ru against the final binary: for 4 letters `cat` equalled an independent `python3 imaplib` `BODY.PEEK[]`, a `dd bs=65536` full copy matched, a `dd bs=1 skip=10 count=20` slice matched, `open(r+b)` and `open(w)` both returned `EROFS`, and `UNSEEN` stayed at 163 before and after — no letter was marked seen. `gofmt -l` on the touched packages lists `internal/mail/models.go` and `internal/vfs/mailbox.go`, unformatted already in `c552f06`; every file this change adds or edits is clean. Live mount against mail.ru INBOX: `cat` byte-identical to an independent `python3 imaplib` `BODY.PEEK[]` fetch for 3 messages (61853/63758/30546), `head -c 100` ok, `dd bs=1 skip=1234 count=99` ok, full `dd` copy ok, read past EOF empty, `\Seen` never set (UNSEEN 163 before and after). Two failures, `stat size` and `tail -c 100`, are the server-size discrepancy documented above; `TestLetterNodeServerSizeExceedsBody` locks that behaviour.

**After review.** The `quick` lens returned 14 findings; 8 were patched in place (connection serialization, NIL-body handling, released-handle errno, write-flag rejection, entry/result logs, and tests for the log line and the `Lookup` wiring), 4 deferred to their own tickets, 2 rejected with reasons. The most serious one was real and is fixed: `SELECT` and `FETCH` ran unguarded on one shared IMAP connection while go-fuse serves requests concurrently, so a parallel read of another mailbox could have answered with the wrong message.

## Plan Change Log

## Review Triage Log

Pass 1 (lens `quick`, one subagent, 14 findings). Verdicts assigned by the parent agent after checking each claim at the cited location; severities from the lens were disregarded.

| # | Finding (location) | Verdict | Route | Evidence |
|---|---|---|---|---|
| 1 | `lettersRepo.go` SELECT→FETCH not atomic, one shared client, concurrent FUSE | `high` | patch — fixed | `app.go` mounts without `SingleThreaded`; `fuse/server.go:500` serializes only when it is set; `di.go` memoizes one `*imapclient.Client`; no mutex existed under `internal/`. Wrong mailbox would be silently served, so the Always rule on byte fidelity was at risk. `mu` now guards SELECT+FETCH in both calls. |
| 2 | `lettersRepo.go` NIL body reported as not-found, contradicting matrix row 6 | `medium` | patch — fixed | go-imap `populateItemData` leaves `Bytes` nil for `BODY[] NIL`, so an existing message returned `ENODATA`. Now yields `[]byte{}` plus a warning; `ENODATA` stays reserved for a gone message. |
| 3 | `letter_test.go` empty-body case asserted a shape production could not return | `medium` | patch — resolved by #2 | Once storage returns `[]byte{}` for a NIL section, the fake's empty body is a faithful shape again. The NIL branch itself sits in `internal/storage` behind a live `*imapclient.Client` and has no unit test — the suite has no IMAP fake; recorded as a known gap below. |
| 4 | `letter.go` released handle read as clean EOF, not the designed `EBADMSG` | `low` | patch — fixed | `Release` nils `data`, `Read` computed a zero-length slice. Now `!ok || body.data == nil` → `EBADMSG`; latent before, but the design rule is now enforced. |
| 5 | `Open` ignored `flags`; `README` promised a read-only filesystem | `medium` | patch — fixed | Confirmed empirically: an `O_WRONLY\|O_TRUNC\|O_CREAT` open returned errno 0 and fetched the whole message before `rawBridge.Write` failed. `muse` does not mount `default_permissions`, so nothing else enforced mode. Now EROFS before any IMAP traffic, asserted through a real mount. |
| 6 | AC #3 log half and `page.go` wiring untested | `medium` | patch — fixed | No test captured slog output and nothing exercised `lettersPage.Lookup`; deleting the mailbox injection would have surfaced only as a runtime error. Added `TestLetterNodeOpenFailureLogsOp` and `TestMountedLetterReadServesSource` (real FUSE mount over a fake repository). |
| 7 | Plan gate `gofmt -l .` fails | rejected | plan amended, no code change | Both flagged files were unformatted at `c552f06` (verified with `git show c552f06:<file> \| gofmt -l`); reformatting them is unrelated churn the plan forbids. The fix belongs to this plan's Verification list, which is now scoped to the touched packages. |
| 8 | `Body` was the only IMAP call without a success log | `low` | patch — fixed | `List` and `Mailboxes` both log at entry; a stalling or 20 MB `cat` was invisible until it failed. Entry log plus a result log with byte count added. |
| 9 | `service.go` mixes `%w` and the broken `%e` | `medium` | defer | `%e` in `List`/`Mailboxes` (untouched lines, baseline) neither formats nor preserves the chain; ours is correct. Fixing the two old call sites is outside this intent. Recorded in `deferred-work.md`. |
| 10 | Vanished mailbox surfaces as `EBADMSG` instead of `ENOENT` | `low` | rejected | Not reachable in everyday use for this tool, and the fix needs a new sentinel plus extra mapping — more than a direct correction. |
| 11 | `ctx` dropped in `Open`/`Read`/`Release` | `low` | defer | Bounded by go-imap's own `respReadTimeout`/`literalReadTimeout`; `Readdir`/`Lookup` behave the same today. Recorded in `deferred-work.md`. |
| 12 | `st_ino` collision now keys content, not just metadata | `medium` | defer | Pre-existing at baseline (`Ino: uint64(letter.ID())`); go-fuse keeps nodeids distinct by (parent, name), so only `ls -i`, `find -samefile` and backup hardlink logic are affected. Recorded in `deferred-work.md`. |
| 13 | `Collect()` buffers a whole message per open with no cap | `medium` | defer | Consequence of the accepted decisions (raw whole message, no cache). Documented in README; bounding it is the caching/streaming task. Recorded in `deferred-work.md`. |
| 14 | Test naming and the case count in Implementation Notes | `low` | patch — fixed | Renamed to `TestLetterNodeReadMatchesRepoBytes`; the count here is corrected to the `-race` total. |

## Design Notes

Read shape to copy (from go-fuse `fs/mem.go`). `Open` performs the one fetch and returns a handle owning those bytes; `Read` only slices them — nothing is cached on the node or in the storage layer:

```go
func (ln *letterNode) Read(ctx context.Context, f fs.FileHandle, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
    body := f.(*letterHandle).data   // bytes fetched in Open, owned by this handle
    if body == nil {
        return nil, syscall.EBADMSG
    }
    start := min(off, int64(len(body)))
    end := min(start+int64(len(dest)), len(body))
    return fuse.ReadResultData(body[start:end]), 0
}
```

Whole-message fetch, per go-imap beta.8:

```go
section := &imap.FetchItemBodySection{Specifier: imap.PartSpecifierNone, Peek: true}
var set imap.UIDSet
set.AddNum(imap.UID(uid))
msgs, err := client.Fetch(&set, &imap.FetchOptions{BodySection: []*imap.FetchItemBodySection{section}}).Collect()
```

The RFC822 size reported by `Getattr` is only a promise when the server transfers that many bytes. Verified against mail.ru: `RFC822.SIZE` depends on the items in the `FETCH` — asking `(RFC822.SIZE BODY.PEEK[])` returns 61853 (equal to the body), asking `(UID RFC822.SIZE BODY.PEEK[HEADER])` returns 64306 for the same message. Listing asks for the size without a body section, so `stat` carries the larger number and `tail -c`, which seeks from the reported end, reads nothing. BINARY/`BINARY.SIZE[]` is not offered by the server (capability: IMAP4rev1 ID XLIST UIDPLUS UNSELECT MOVE LIST-STATUS IDLE), so there is no cheap authoritative length. Agreed with the human: keep the reported size, document it, and open a separate task for a `stat` size that matches the served bytes.

## Verification

**Commands:**
- `go build ./...` -- expected: compiles clean.
- `go vet ./...` -- expected: no findings.
- `go test -race -count=1 ./...` -- expected: new read-path tests pass; suite green.
- `gofmt -l internal/vfs internal/storage internal/mail` -- expected: only `internal/mail/models.go` and `internal/vfs/mailbox.go`, both unformatted in the baseline and untouched by this change; every file this change adds or edits is clean.

**Manual checks:**
- Build, mount with `config/cfg.yaml` in a scratch mountpoint, then: `ls` a mailbox, `cat` one letter and diff it against the same message downloaded by any IMAP client; `head -c`/`tail -c` the same file; `dd if=<letter.eml> bs=1 skip=N count=M` for an arbitrary slice.
- Confirm no side effect: after `cat` of an unread letter the server still lists it as unread (no `\Seen` flag added).
- Compare `stat` size with the transferred length on the target server; where they differ, expect `tail -c` to read nothing (documented, tracked separately).

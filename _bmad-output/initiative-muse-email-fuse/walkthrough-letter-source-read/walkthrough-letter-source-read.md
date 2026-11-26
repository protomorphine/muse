# Review: serve the letter source on read

Target: commit `130bbfe405e9d77035736283d9f3fe89dac8c7d8` on `feat/mail-reading` — `feat(vfs): serve the letter source on read` (10 files, +939/−17).
Plan: [plan-read-letter-content.md](../plan-read-letter-content.md) · Review log: [walkthrough-letter-source-read-log.md](walkthrough-letter-source-read-log.md)

Statuses: `[x]` accepted by the reviewer, `[ ]` unvisited, in progress or reopened. Work done on a block does not accept it — only the reviewer says so.

---

## [x] Block 1 — Intent · _accepted after review_

Verbatim from the plan's approved intent ([plan-read-letter-content.md](../plan-read-letter-content.md), frozen `## Intent`).

**Problem:** muse lists mailboxes and letters, but a letter file has no read path: `letterNode` implements only `Getattr`, and `cat` on any `.eml` fails. The roadmap in README.md names this the top missing feature.

**Approach:** Give `letterNode` a real `read()` by fetching the message source from IMAP by UID and serving it as bytes, wired through the existing layers (vfs → EmailService → LettersRepository → go-imap). Attachments stay out of scope.

**Decisions:** Reading is a pure view — the body is fetched with `BODY.PEEK[]`, so the server never sets `\Seen` and the unread counters stay put (Q1). No body cache: nothing is memoized across opens; one open performs one fetch and holds those bytes in its file handle until release, so `less` does not re-download per read (Q2). Capping/LRU caching of bodies is a separate task. A letter file is the raw message source, attachment bytes included — no MIME parsing, no part selection, no size recomputation, no file renaming; text-only rendering lives in the deferred attachments task (Q3).

---

## [ ] Block 2 — Broad strokes · _current_

Five places to open, in order, and what each is:

1. [internal/vfs/letter.go:47](../../../internal/vfs/letter.go) — `letterNode.Open`: the FUSE entry point, where a letter is fetched once and attached to the file handle.
2. [internal/storage/lettersRepo.go:78](../../../internal/storage/lettersRepo.go) — `lettersRepo.Body`: the only place that talks to IMAP about message content.
3. [internal/mail/repository.go:5](../../../internal/mail/repository.go) — `LettersRepository.Body`: the domain seam that keeps `vfs` away from go-imap.
4. [internal/vfs/page.go:70](../../../internal/vfs/page.go) — `lettersPage.Lookup`: where a listed letter becomes a node that knows its mailbox and its service.
5. [internal/vfs/mount_test.go:100](../../../internal/vfs/mount_test.go) — a test that mounts the filesystem over a fake repository and reads through the kernel.

The mechanism: kernel `open` → `letterNode.Open` → `EmailService.Body` → `lettersRepo.Body` → `UID FETCH (BODY.PEEK[])`; the bytes then live only in that open handle, and `Read` slices them.

---

## [ ] Block 3 — Slice: the letter file and its handle

Everything about a letter's content sits in [internal/vfs/letter.go](../../../internal/vfs/letter.go): `letterHandle` owns the fetched bytes, `Open` fills it, `Read` serves slices of it, `Release` empties it.

- [internal/vfs/letter.go:31](../../../internal/vfs/letter.go) — `letterHandle`, one per open.
- [internal/vfs/letter.go:83](../../../internal/vfs/letter.go) — `Read`: offset and end clamping, so a read at or past the end serves nothing.
- [internal/vfs/letter.go:47](../../../internal/vfs/letter.go) — `Open` deliberately returns no `FOPEN_KEEP_CACHE`.

## [ ] Block 4 — Slice: what IMAP is asked for

[internal/storage/lettersRepo.go:78](../../../internal/storage/lettersRepo.go) selects the mailbox, fetches the whole message by UID with `BODY.PEEK[]`, and treats a message the server no longer returns as `mail.ErrLetterNotFound`.

- [internal/storage/lettersRepo.go:95](../../../internal/storage/lettersRepo.go) — the `Peek: true` section, which is what keeps reading a letter free of side effects.
- [internal/storage/lettersRepo.go:98](../../../internal/storage/lettersRepo.go) — `imap.UIDSetNum`, passed by value: `imapwire.NumSetKind` panics on a pointer.
- [internal/storage/lettersRepo.go:122](../../../internal/storage/lettersRepo.go) — a NIL body section becomes an empty file, not a missing letter.

## [ ] Block 5 — Slice: the domain seam

[internal/mail/repository.go:5](../../../internal/mail/repository.go) widens the repository interface; [internal/mail/service.go:33](../../../internal/mail/service.go) exposes it to `vfs`; [internal/storage/cache/lettersRepo.go:60](../../../internal/storage/cache/lettersRepo.go) delegates `Body` without caching anything; [internal/mail/errors.go:7](../../../internal/mail/errors.go) is the sentinel that lets `vfs` tell "gone" from "broken".

## [ ] Block 6 — Slice: one connection, concurrent requests

The selected mailbox is state on the connection, and one `*imapclient.Client` is shared by every node, while go-fuse serves requests in parallel. [internal/storage/lettersRepo.go:21](../../../internal/storage/lettersRepo.go) adds `mu`; [internal/storage/lettersRepo.go:33](../../../internal/storage/lettersRepo.go) and [internal/storage/lettersRepo.go:81](../../../internal/storage/lettersRepo.go) hold `SELECT`+`FETCH` together.

Without this, a parallel read of another mailbox could answer with a different message carrying the same UID.

## [ ] Block 7 — Slice: errors, errno, and refusals

[internal/vfs/letter.go:112](../../../internal/vfs/letter.go) maps failures: gone → `ENODATA`, anything else → `EBADMSG`. [internal/vfs/letter.go:51](../../../internal/vfs/letter.go) refuses a write-open with `EROFS` before any bytes move, which is what makes the README's read-only promise true.

## [ ] Block 8 — Slice: what the tests claim

- [internal/vfs/letter_test.go](../../../internal/vfs/letter_test.go) — 27 cases over a fake repository: slices, EOF, errno map, one-fetch-per-open, released handle, log content.
- [internal/vfs/mount_test.go](../../../internal/vfs/mount_test.go) — two cases through a real FUSE mount: `Lookup` wiring proven end to end, and a write-open refused.
- Known gaps, found while reviewing Block 1: `internal/storage` and `internal/mail` have no test files at all, so two safety-critical lines are unproven by anything executable — `Peek: true` at [internal/storage/lettersRepo.go:95](../../../internal/storage/lettersRepo.go) (dropping it would silently mark letters seen on the real mailbox) and the `SELECT`+`FETCH` mutex at [internal/storage/lettersRepo.go:21](../../../internal/storage/lettersRepo.go). The mounted tests set `SingleThreaded: true` ([internal/vfs/mount_test.go:47](../../../internal/vfs/mount_test.go)), so they cannot cover concurrency either.
- The NIL-body branch lives in `internal/storage` behind a live client and is exercised only through the fake.

## [ ] Block 9 — Slice: reported size versus served bytes

`stat` reports the server's RFC 822 size; the bytes come from `BODY.PEEK[]`. On mail.ru those two differ — the reported size was about 4% larger on every message checked, so `tail -c` seeks past the real end and reads nothing. Kept as-is by the reviewer's decision, documented in the README, and its own ticket in [deferred-work.md](../deferred-work.md).

- [internal/vfs/letter.go:35](../../../internal/vfs/letter.go) — `Getattr`, unchanged from before this commit.
- [internal/vfs/letter_test.go:345](../../../internal/vfs/letter_test.go) — `TestLetterNodeServerSizeExceedsBody` locks the behaviour instead of hiding it.

---

## [ ] Block 10 — Periphery

- [README.md](../../../README.md) — status table, "Reading a letter", behavior notes on `\Seen`, no caching, serialization, and the size caveat.
- [deferred-work.md](../deferred-work.md) — six tickets split off this change: attachments, body caching, true `stat` size, `%e`→`%w`, unique `st_ino`, cancellation, bounded memory.

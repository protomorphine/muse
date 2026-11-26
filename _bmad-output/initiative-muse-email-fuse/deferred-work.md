# Deferred work

- source_plan: `_bmad-output/initiative-muse-email-fuse/plan-read-letter-content.md`
  summary: Handle message attachments — MIME part navigation, text-only rendering of a letter, and attachment bytes as their own nodes.
  evidence: User excluded attachments at request time ("вложения не берём — сделаем в рамках следующей задачи"); reading the raw message source works without any part-level handling.

- source_plan: `_bmad-output/initiative-muse-email-fuse/plan-read-letter-content.md`
  summary: Cache fetched letter bodies across opens (capped or LRU), so repeated reads of the same letter do not re-download it.
  evidence: User chose the no-cache option for this task and said caching belongs in a separate task; this plan keeps bodies only inside an open file handle.

- source_plan: `_bmad-output/initiative-muse-email-fuse/plan-read-letter-content.md`
  summary: Make the letter's `stat` size equal the number of bytes `read()` serves, so seek-from-end tools (`tail -c`, `less` percent) are correct on servers that over-report `RFC822.SIZE`.
  evidence: Live check on mail.ru showed `RFC822.SIZE` 64306 for UID 1797 when listed without a body section, while `BODY.PEEK[]` transfers 61853; the human chose to document this rather than renegotiate the frozen "Getattr reports RFC822 size" rule, and mail.ru offers no BINARY/`BINARY.SIZE[]` capability to get the true length cheaply.

- source_plan: `_bmad-output/initiative-muse-email-fuse/plan-read-letter-content.md`
  summary: Replace the broken `%e` error verb with `%w` in `EmailService.List` and `EmailService.Mailboxes`, so wrapped errors stay readable and introspectable.
  evidence: Review found `fmt.Errorf("...: %e", err)` neither preserves `errors.Is` nor formats cleanly (verified with a scratch program: the message renders as `&%!e(string=...)`); both call sites are untouched baseline lines, and the plan forbids fixing unrelated defects in this change.

- source_plan: `_bmad-output/initiative-muse-email-fuse/plan-read-letter-content.md`
  summary: Honor the FUSE request context in the IMAP layer so an in-flight message download can be cancelled by unmount or by a dying client.
  evidence: `Open`/`Read`/`List` discard `fuse.Context.Cancel`; the wait is bounded only by go-imap's `respReadTimeout` (30s) and `literalReadTimeout` (5m), so an unmount can block a worker for minutes. Same pattern already exists in `Readdir`/`Lookup`.

- source_plan: `_bmad-output/initiative-muse-email-fuse/plan-read-letter-content.md`
  summary: Give letters inode numbers that are unique per (mailbox, UID), so `ls -i`, `find -samefile` and backup hardlink detection do not treat two different messages as one file.
  evidence: `st_ino` is `uint64(letter.ID())` from the baseline, and UIDs are mailbox-local; now that `read()` serves content, a collision makes two different letters look like the same file with the same content. The plan's frozen rules exclude fixing it here.

- source_plan: `_bmad-output/initiative-muse-email-fuse/plan-read-letter-content.md`
  summary: Bound the memory a read can take — cap, partial fetch, or streaming — so concurrent readers of a large mailbox cannot hold many whole messages at once.
  evidence: `FetchCommand.Collect()` buffers each message whole and every open holds its own copy; the accepted decisions (raw whole message, no cache across opens) make this the design, so the countermeasure belongs to the body-caching task.

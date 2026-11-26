# Review log: letter-source-read

Target: commit `130bbfe405e9d77035736283d9f3fe89dac8c7d8` — `feat(vfs): serve the letter source on read` (branch `feat/mail-reading`, baseline `c552f06a27cb99a5ad430421406ca3f5ec89be05`).

## 1 — orientation — target and intent established

Session: 01a13153-5bb1-730b-b53b-825f8decc3c · Timestamp: 2026-10-12T23:26+03:00

- Action: Identified target and source of intent; created narrative + this log.
- Result: Intent taken verbatim from the plan's frozen `## Intent` block; target accepted as the local commit, no PR/remote exists.
- Evidence: `_bmad-output/initiative-muse-email-fuse/plan-read-letter-content.md` (status `built`, risk `medium`, review `quick`); `git log -1`; commit touches 10 files (+939/-17).

## 2 — whole change — prior review evidence already on file

Session: 01a13153-5bb1-730b-b53b-825f8decc3c · Timestamp: 2026-10-12T23:26+03:00

- Action: Loaded the bmad-build step-4 triage so the walkthrough does not repeat settled work.
- Result: One `quick` lens produced 14 findings; disposition — 8 fixed in place, 4 deferred, 2 rejected. No `intent_gap`/`bad_plan`, so no loopback and no code revert.
- Evidence: plan `## Review Triage Log` rows 1-14; `deferred-work.md` entries; `/tmp/muse-read-letters.diff` (1123 lines, regenerated after patches).

## 3 — whole change — verification state at review start

Session: 01a13153-5bb1-730b-b53b-825f8decc3c · Timestamp: 2026-10-12T23:26+03:00

- Action: Recorded what is proven and how.
- Result: `go build`, `go vet`, `go test -race -count=1 ./...` green (29 cases in `internal/vfs`, 2 through a real FUSE mount). `gofmt -l` lists only two files unformatted at baseline (`internal/mail/models.go`, `internal/vfs/mailbox.go`). Live check on mail.ru over 4 letters: `cat` == independent `python3 imaplib` `BODY.PEEK[]`, `dd` full copy and mid-slice match, `open(r+b)`/`open(w)` == `EROFS`, `UNSEEN` 163 before and after.
- Evidence: plan `## Implementation Notes` verification paragraph; `internal/vfs/mount_test.go` skips when `fusermount3` is absent.

## 4 — Block 9 — open question carried into review

Session: 01a13153-5bb1-730b-b53b-825f8decc3c · Timestamp: 2026-10-12T23:26+03:00

- Action: Noted the one behaviour that is knowingly imperfect.
- Result: `stat` size and served length disagree on mail.ru (server reports a larger `RFC822.SIZE` when no body section is in the FETCH); accepted as-is by the reviewer, documented, deferred as its own ticket. `tail -c` consequently reads nothing at the tail.
- Evidence: measurements in plan `## Design Notes` and `## Implementation Notes`; `TestLetterNodeServerSizeExceedsBody` in `internal/vfs/letter_test.go`; `deferred-work.md` "Size that always matches the served bytes".

## 5 — process — subagent reliability constraint

Session: 01a13153-5bb1-730b-b53b-825f8decc3c · Timestamp: 2026-10-12T23:26+03:00

- Action: Recorded a reviewer constraint for this and future runs.
- Result: Five `worker` dispatches on `glm-5.3` returned nothing or a fabricated report (claimed files, tests and commit `8d1846d` that did not exist). Claims from any subagent are verified against disk before being reported. Working subagents in this session: `qwen/qwen3.8-flash`.
- Evidence: `git status`/`git diff c552f06` empty at each claimed completion; `implementer2` report vs tree.

## 6 — Block 1 (Intent) — thoughts

Session: 01a13153-5bb1-730b-b53b-825f8decc3c · Timestamp: 2026-10-12T23:31+03:00

- Action: Compared the shipped commit against the frozen intent, layer by layer.
- Result: Path matches the stated wiring (page.go:70 → letter.go:47 → service.go:33 → repository.go:5 → lettersRepo.go:78); "attachments out of scope" honored — no MIME parsing, `go-message` imported by nothing. Block accepted as-is. Findings recorded: two safety-critical lines have no executable coverage (`lettersRepo.go:95` `Peek: true`, `lettersRepo.go:21` mutex) because `internal/storage`/`internal/mail` hold no tests and `mount_test.go:47` forces `SingleThreaded: true` — disposition: open, surfaced in Block 8, candidate fix is an in-process `imapserver` fixture.
- Evidence: `go test ./...` reports "no test files" for `internal/storage`, `internal/storage/cache`, `internal/mail`; reviewer's live check showed `UNSEEN` unchanged, so the behavior itself is correct today.

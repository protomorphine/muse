# muse — email fuse

Browse your IMAP mail over the filesystem.

`muse` mounts a virtual FUSE filesystem where each IMAP mailbox becomes a
directory and each message becomes a file. List your mailboxes, page through
messages, inspect their metadata, and read them with plain shell tools — `ls`,
`stat`, `find`, `cat` — no mail client required.

## Status

| Feature | Supported |
|---|---|
| List mailboxes (with total / unread counts) | ✅ |
| List letters in a mailbox (paged) | ✅ |
| Letter metadata (sender, subject, date, size) via file name / `stat` | ✅ |
| Read letter content (`cat letter.eml`) | ✅ |
| **Attachments as separate files** | ❌ not supported yet |
| **Send mail (SMTP / outbox)** | ❌ not supported yet |

Attachments and sending mail are planned — see
[Roadmap](#roadmap--planned-features). Everything below documents what works
**today**.

## Requirements

- Linux with FUSE 3 (`fusermount3`, from the `fuse3` package on most distros)
- Go 1.26+ to build
- An IMAP account reachable over TLS (port 993)

## Build & run

```sh
go build -o muse ./cmd/muse
./muse -config /path/to/config.yaml
```

If `-config` is omitted, muse looks for the configuration file at:

1. `$XDG_CONFIG_HOME/muse/config.yaml`
2. `~/.config/muse/config.yaml`

Create the `mountpoint` directory beforehand (`mkdir -p /mnt/mail`) — FUSE
mounts onto an existing directory and fails if it is missing. Stop muse with
`Ctrl-C` (SIGINT) or
SIGTERM: it unmounts the filesystem cleanly on shutdown. If muse ever hangs,
unmount manually with `fusermount3 -u <mountpoint>`.

## Configuration

The config file is YAML:

```yaml
mountpoint: "/mnt/mail"

imap:
  addr: "imap.example.com:993"
  login: "you@example.com"
  pass: "<app password>"

pagination:
  pageSize: 10
```

| Field | Description |
|---|---|
| `mountpoint` | Directory where the filesystem is mounted |
| `imap.addr` | IMAP server host:port. muse always connects via TLS |
| `imap.login` | IMAP account login / email address |
| `imap.pass` | IMAP account password |
| `pagination.pageSize` | How many letters each directory page shows. When a page is full, a `next/` subdirectory appears to step further |

muse logs to stderr (timestamped, human-readable). Logins happen at startup;
if the IMAP server is unreachable or credentials are wrong, muse exits with
an error.

### Security note

The config file contains your account password in plain text:

- Restrict its permissions: `chmod 600 config.yaml`
- Prefer an **app password** (mail.ru, Gmail, Yandex all support them) over
  your main account password, so you can revoke access without changing your
  password
- Do not commit configs with real credentials to version control — keep the
  real file in `~/.config/muse/` and ship only a template with placeholder
  values

## Using the filesystem

Once mounted at `/mnt/mail`:

### Mailboxes

The root directory lists your IMAP mailboxes. Each name carries live counters:

```sh
ls /mnt/mail
# Inbox  📁 : 1234, ✉ : 5  Sent  📁 : 87  Drafts  📁 : 3  Trash  📁 : 12, ✉ : 1
```

`📁` = total messages, `✉` = unread (shown only when > 0). (The counters are
labelled with Nerd Font glyphs — on a terminal without such a font they may
render as boxes or blanks; the names still work for `cd`/tab-completion.)
Slashes in mailbox names are replaced with `:` so they stay valid path
components.

### Letters

Each mailbox directory contains one file per message, on the current page:

```sh
ls "/mnt/mail/Inbox  📁 : 1234, ✉ : 5"
# [42] <alice@example.com>: Quarterly report.eml
# [43] <bob@example.com>: <empty subject>.eml
# next/
```

File names encode the message metadata: `[UID] <from>: subject.eml`
(`/` in subjects becomes `_`, empty subjects show as `<empty subject>`).
When a page contains exactly `pageSize` messages, a `next/` subdirectory
appears — `ls` it to fetch the following page:

```sh
ls "/mnt/mail/Inbox  .../next/next"
```

Letters are newest-first. A file's timestamp is the message date and its
reported size is the RFC 822 size of the message:

```sh
stat "/mnt/mail/Inbox  📁 : 1234, ✉ : 5/[42] <alice@example.com>: Quarterly report.eml"
```

### Reading a letter

`cat` serves the raw message source: headers, body and any attachment bytes,
exactly as the IMAP server reports it.

```sh
cat "/mnt/mail/Inbox  📁 : 1234, ✉ : 5/[42] <alice@example.com>: Quarterly report.eml"
head -c 100 "/mnt/mail/.../letter.eml"   # partial reads and offsets work
dd if="/mnt/mail/.../letter.eml" bs=1 skip=40 count=20 of=slice.bin
less "/mnt/mail/.../letter.eml"          # one download, not one per screen
```

The file is the whole message, so an attachment arrives as a MIME part inside
it, not as a separate file — see [Roadmap](#roadmap--planned-features).

Some servers report a message size larger than the bytes they transfer for the
same message (mail.ru does: `RFC822.SIZE` depends on which items the `FETCH`
asks for). `stat` shows the reported size, while `cat` serves exactly the
transferred bytes, so `tail -c N` — which seeks from the reported end — can
print nothing for the last bytes of a letter. `cat`, `head -c`, and `dd`
slices at any offset inside the transferred bytes are unaffected.

### What you *cannot* do yet

```sh
cat "/mnt/mail/.../letter.eml/attachment.pdf"  # ❌ attachment parts are not separate files yet
echo "hi" > /mnt/mail/...                      # ❌ read-only: the open fails with EROFS, no mail is fetched
```

Writing is refused before anything is downloaded: `open()` with `O_WRONLY` or
`O_RDWR` returns `EROFS` without touching IMAP, and `O_TRUNC` has no effect.

## Behavior notes

- Reading a letter never marks it as seen: the source is fetched with
  `BODY.PEEK[]`, so unread counters stay put.
- `stat` reports the size the server gave for the message. Where that size and
  the transferred body disagree (mail.ru), the tail of the file reads as EOF —
  see [Reading a letter](#reading-a-letter). Getting a size that always matches
  the served bytes is a separate task.
- Message bodies are **not** cached. Each `open()` performs one IMAP fetch and
  keeps the bytes for the lifetime of that open file handle, so `less` does not
  re-download per screen — but a second `cat` downloads again. Capping/LRU
  caching of bodies is a separate task.
- Concurrent opens each hold their own copy of a message. `grep -r` over a
  mailbox therefore downloads every letter it touches and keeps each one in
  memory until its read finishes; commands that touch a whole folder can pull
  hundreds of megabytes at once.
- `SELECT` and `FETCH` on the shared IMAP connection are serialized by a mutex,
  because the selected mailbox is connection state while the kernel serves
  filesystem requests in parallel. One connection means one mailbox command at
  a time: a large download blocks other reads until it finishes.
- Mailbox lists and letter pages are cached **in memory for the lifetime of
  the process** — new mail arriving on the server won't show up until you
  restart muse.
- The IMAP connection is opened once at startup; if the server drops it,
  restart muse.

## Roadmap / planned features

- **Attachments** — navigate MIME parts, so an attachment is its own file and a
  letter can be shown as text. Until then `read()` returns the whole raw
  message, attachment bytes included.
- **Cache letter bodies** — keep fetched sources (capped or LRU) so repeated
  opens of the same letter do not re-download it.
- **Size that always matches the served bytes** — report a `stat` size equal to
  what `read()` returns, so `tail -c` works even on servers whose
  `RFC822.SIZE` exceeds the transferred body (mail.ru).
- **Send mail over the filesystem** — the intended UX (not implemented):

  ```sh
  mkdir -p /mnt/mail/drafts/letter1
  echo "test@gmail.com"                 > /mnt/mail/drafts/letter1/to
  echo "cc@example.com, cc2@example.com"> /mnt/mail/drafts/letter1/cc
  echo "me@example.com"                 > /mnt/mail/drafts/letter1/from
  echo "Example subject"               > /mnt/mail/drafts/letter1/subject
  echo "Example body"                  > /mnt/mail/drafts/letter1/body
  cp /path/to/document.pdf /mnt/mail/drafts/letter1/attachments/

  mv /mnt/mail/drafts/letter1 /mnt/mail/outbox/   # triggers the send

  ls /mnt/mail/sent/          # on success: a copy lands here
  ls /mnt/mail/failed/        # on failure: the draft lands here
  cat /mnt/mail/failed/letter1/error
  ```

  Prepared `.eml` files would be sendable the same way:
  `mv letter.eml /mnt/mail/outbox/`.
- **Live updates** — refresh cached mailbox/letter listings without a restart
  (e.g. IMAP IDLE).

## Architecture

```
cmd/muse/            entrypoint — sets up logging, runs the app
internal/app/        lifecycle: load config, mount FUSE, graceful shutdown
internal/vfs/        FUSE nodes: mailbox dir, paged letter dirs, letter files
internal/mail/       domain model + repository interfaces (EmailService)
internal/storage/    IMAP-backed repositories (go-imap/v2)
internal/storage/cache/  in-memory caches for mailboxes and letter pages
internal/config/     YAML config loading (cleanenv)
internal/log/        slog helper attrs
```

Key dependencies: [go-fuse/v2](https://github.com/hanwen/go-fuse) for the
filesystem, [go-imap/v2](https://github.com/emersion/go-imap) for IMAP.

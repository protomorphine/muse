package vfs

import (
	"context"
	"errors"
	"log/slog"
	"syscall"

	"protomorphine/muse/internal/log"
	"protomorphine/muse/internal/mail"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

type letterNode struct {
	fs.Inode
	mailbox string
	ms      *mail.EmailService
	letter  mail.LetterSummary
}

var (
	_ = fs.NodeGetattrer((*letterNode)(nil))
	_ = fs.NodeOpener((*letterNode)(nil))
	_ = fs.NodeReader((*letterNode)(nil))
	_ = fs.NodeReleaser((*letterNode)(nil))
)

// letterHandle owns the message source fetched for a single open.
type letterHandle struct {
	data []byte
}

func (ln *letterNode) Getattr(ctx context.Context, f fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	out.Mode = 0o440 | fuse.S_IFREG
	out.Mtime = uint64(ln.letter.Date().Unix())
	out.Size = uint64(ln.letter.Size())

	return 0
}

// Open fetches the whole message source once and hands it to the file handle.
//
// The source is fetched with BODY.PEEK[], so opening a letter never marks it
// as seen on the server.
func (ln *letterNode) Open(ctx context.Context, flags uint32) (fs.FileHandle, uint32, syscall.Errno) {
	const op = "internal.vfs.letterNode.Open"

	// The filesystem is read-only: a write-open must fail here instead of
	// downloading the whole message first and failing later inside the kernel.
	if flags&syscall.O_ACCMODE != syscall.O_RDONLY {
		slog.Error("error while opening letter for writing",
			log.Op(op),
			slog.String("mailbox", ln.mailbox),
			slog.Uint64("uid", uint64(ln.letter.ID())),
			slog.Uint64("flags", uint64(flags)),
		)

		return nil, 0, syscall.EROFS
	}

	body, err := ln.ms.Body(ln.mailbox, ln.letter.ID())
	if err != nil {
		errno := ln.errno(err)
		slog.Error("error while opening letter",
			log.Op(op),
			slog.String("mailbox", ln.mailbox),
			slog.Uint64("uid", uint64(ln.letter.ID())),
			log.Err(err),
		)

		return nil, 0, errno
	}

	// No fuse.FOPEN_KEEP_CACHE: the bytes live only in this handle, so the
	// kernel must drop its page cache on release instead of serving a
	// subsequent open from a cache this filesystem no longer backs.
	return &letterHandle{data: body}, 0, 0
}

// Read serves a slice of the source fetched by Open.
func (ln *letterNode) Read(ctx context.Context, f fs.FileHandle, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	const op = "internal.vfs.letterNode.Read"

	body, ok := f.(*letterHandle)
	if !ok || body.data == nil {
		slog.Error("error while reading letter: no message behind the handle",
			log.Op(op),
			slog.String("mailbox", ln.mailbox),
			slog.Uint64("uid", uint64(ln.letter.ID())),
		)

		return nil, syscall.EBADMSG
	}

	start := min(max(off, 0), int64(len(body.data)))
	end := min(start+int64(len(dest)), int64(len(body.data)))

	return fuse.ReadResultData(body.data[start:end]), 0
}

// Release drops the message source held by the handle.
func (ln *letterNode) Release(ctx context.Context, f fs.FileHandle) syscall.Errno {
	if fh, ok := f.(*letterHandle); ok {
		fh.data = nil
	}

	return 0
}

func (ln *letterNode) errno(err error) syscall.Errno {
	if errors.Is(err, mail.ErrLetterNotFound) {
		return syscall.ENODATA
	}

	return syscall.EBADMSG
}

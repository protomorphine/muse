package vfs

import (
	"context"
	"syscall"

	"protomorphine/muse/internal/mail"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

type letterNode struct {
	fs.Inode
	letter mail.LetterSummary
}

var _ = fs.NodeGetattrer((*letterNode)(nil))
// var _ = fs.NodeReader((*letterNode)(nil))

func (ln *letterNode) Getattr(ctx context.Context, f fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	out.Mode = 0o440 | fuse.S_IFREG
	out.Mtime = uint64(ln.letter.Date().Unix())
	out.Size = uint64(ln.letter.Size())

	return 0
}

// func (ln *letterNode) Read(ctx context.Context, f fs.FileHandle, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
//
// }

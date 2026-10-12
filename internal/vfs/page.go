package vfs

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"syscall"
	"time"

	"protomorphine/muse/internal/log"
	"protomorphine/muse/internal/mail"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

type lettersPage struct {
	fs.Inode
	mailbox    mail.MailboxEntry
	skip, take uint32
	ms         *mail.EmailService
}

var (
	_ = fs.NodeReaddirer((*lettersPage)(nil))
	_ = fs.NodeLookuper((*lettersPage)(nil))
	_ = fs.NodeGetattrer((*lettersPage)(nil))
)

const next = "next"

func (lp *lettersPage) Readdir(ctx context.Context) (fs.DirStream, syscall.Errno) {
	letters, err := lp.ms.List(lp.mailbox.Name(), lp.skip, lp.take)
	if err != nil {
		slog.Error("error while getting letters from inbox", log.Err(err))
		return nil, syscall.EBADMSG
	}

	entries := make([]fuse.DirEntry, 0, len(letters)+1)
	for _, letter := range letters {
		entries = append(entries, fuse.DirEntry{
			Name: getFileName(letter),
			Mode: fuse.S_IFREG,
			Ino:  uint64(letter.ID()),
		})
	}

	if len(letters) == int(lp.take) {
		entries = append(entries, fuse.DirEntry{Name: next, Mode: fuse.S_IFDIR})
	}
	return fs.NewListDirStream(entries), 0
}

func (lp *lettersPage) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	if name == next {
		return lp.NewInode(ctx, lp.next(), fs.StableAttr{Mode: fuse.S_IFDIR}), 0
	}

	letters, err := lp.ms.List(lp.mailbox.Name(), lp.skip, lp.take)
	if err != nil {
		slog.Error("error while getting letters from inbox", log.Err(err))
		return nil, syscall.EBADMSG
	}

	for _, letter := range letters {
		fileName := getFileName(letter)

		if fileName == name {
			node := &letterNode{letter: letter, mailbox: lp.mailbox.Name(), ms: lp.ms}
			stableAttr := fs.StableAttr{Mode: fuse.S_IFREG, Ino: uint64(letter.ID())}

			return lp.NewInode(ctx, node, stableAttr), 0
		}
	}

	return nil, syscall.ENOENT
}

func (lp *lettersPage) Getattr(ctx context.Context, f fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	out.Mode = fuse.S_IFDIR
	out.Mtime = uint64(time.Now().Unix())

	return 0
}

func (lp *lettersPage) next() *lettersPage {
	return &lettersPage{ms: lp.ms, skip: lp.skip + lp.take, take: lp.take, mailbox: lp.mailbox}
}

func getFileName(letter mail.LetterSummary) string {
	subj := strings.ReplaceAll(letter.Subject(), "/", "_")

	if subj == "" {
		subj = "<empty subject>"
	}

	return fmt.Sprintf("[%d] <%s>: %s.eml", letter.ID(), letter.From(), subj)
}

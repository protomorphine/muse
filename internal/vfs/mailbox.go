package vfs

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"syscall"

	"protomorphine/muse/internal/config"
	"protomorphine/muse/internal/log"
	"protomorphine/muse/internal/mail"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

// Mailbox struct    represents a node for mailbox
type Mailbox struct {
	fs.Inode
	cfg *config.PagedInboxSettings
	ms  *mail.EmailService
}

var (
	_ = fs.NodeReaddirer((*Mailbox)(nil))
	_ = fs.NodeLookuper((*Mailbox)(nil))
)

func NewMailbox(srv *mail.EmailService, cfg *config.PagedInboxSettings) *Mailbox {
	return &Mailbox{ms: srv, cfg: cfg}
}

func (m *Mailbox) Readdir(ctx context.Context) (fs.DirStream, syscall.Errno) {
	mailboxes, err := m.ms.Mailboxes()
	if err != nil {
		slog.Error("error while getting available mailboxes", log.Err(err))
		return nil, syscall.EBADMSG
	}

	entries := make([]fuse.DirEntry, 0, len(mailboxes))

	for _, mailbox := range mailboxes {
		entries = append(entries, fuse.DirEntry{Name: getDirName(mailbox), Mode: fuse.S_IFDIR})
	}

	return fs.NewListDirStream(entries), 0
}

func (m *Mailbox) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	mailboxes, err := m.ms.Mailboxes()
	if err != nil {
		slog.Error("error while getting available mailboxes", log.Err(err))
		return nil, syscall.EBADMSG
	}

	for _, mailbox := range mailboxes {
		if getDirName(mailbox) == name {
			return m.NewInode(
				ctx,
				&lettersPage{ms: m.ms, skip: 0, take: uint32(m.cfg.PageSize), mailbox: mailbox},
				fs.StableAttr{Mode: fuse.S_IFDIR},
			), 0
		}
	}

	return nil, syscall.ENOENT
}

func getDirName(mailbox mail.MailboxEntry) string {
	name := strings.ReplaceAll(mailbox.Name(), "/", ":")

	name += fmt.Sprintf("  : %d", mailbox.TotalMessages())

	if (mailbox.UnreadMessages() > 0) {
		name += fmt.Sprintf(",  : %d", mailbox.UnreadMessages())
	}

	return name;
}

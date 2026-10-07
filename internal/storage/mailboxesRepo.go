package storage

import (
	"fmt"
	"log/slog"

	"protomorphine/muse/internal/log"
	"protomorphine/muse/internal/mail"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

type mailboxesRepo struct {
	client *imapclient.Client
}

var _ = mail.MailboxesRepository((*mailboxesRepo)(nil))

func NewMailboxesRepo(client *imapclient.Client) mail.MailboxesRepository {
	return &mailboxesRepo{client: client}
}

func (mr *mailboxesRepo) Mailboxes() ([]mail.MailboxEntry, error) {
	const op = "internal.storage.mailboxesRepo.Mailboxes"

	slog.Info("getting mailbox list", log.Op(op))

	opts := &imap.ListOptions{ReturnStatus: &imap.StatusOptions{NumMessages: true, NumUnseen: true}}
	data, err := mr.client.List("", "*", opts).Collect()
	if err != nil {
		return nil, fmt.Errorf("%s: error while getting mailboxes: %v", op, err)
	}

	slog.Info("mailboxes list reveived", log.Op(op), slog.Int("count", len(data)))

	mailboxes := make([]mail.MailboxEntry, 0, len(data))
	for _, item := range data {
		mailboxes = append(mailboxes, mail.NewMailboxEntry(item.Mailbox, int32(*item.Status.NumMessages), int32(*item.Status.NumUnseen)))
	}

	return mailboxes, nil
}

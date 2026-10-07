package cache

import (
	"sync"

	"protomorphine/muse/internal/mail"
)

type memMailboxesRepo struct {
	inner     mail.MailboxesRepository
	mailboxes []mail.MailboxEntry
	mu        *sync.RWMutex
}

var _ = mail.MailboxesRepository((*memMailboxesRepo)(nil))

func NewMailboxesCache(inner mail.MailboxesRepository) mail.MailboxesRepository {
	return &memMailboxesRepo{
		inner: inner,
		mu:    &sync.RWMutex{},
	}
}

func (mmr *memMailboxesRepo) Mailboxes() ([]mail.MailboxEntry, error) {
	if mmr.mailboxes != nil {
		return mmr.mailboxes, nil
	}

	mmr.mu.Lock()
	defer mmr.mu.Unlock()

	if mmr.mailboxes != nil {
		return mmr.mailboxes, nil
	}

	mailboxes, err := mmr.inner.Mailboxes()
	if err != nil {
		return nil, err
	}

	mmr.mailboxes = mailboxes
	return mailboxes, nil
}

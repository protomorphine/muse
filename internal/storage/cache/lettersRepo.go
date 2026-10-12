package cache

import (
	"sync"

	"protomorphine/muse/internal/mail"
)

type cacheKey struct {
	mailbox    string
	skip, take uint32
}

type memLettersRepo struct {
	inner mail.LettersRepository
	mu    *sync.RWMutex
	m     map[cacheKey][]mail.LetterSummary
}

var _ = mail.LettersRepository((*memLettersRepo)(nil))

func NewLettersCache(inner mail.LettersRepository) mail.LettersRepository {
	return &memLettersRepo{
		inner: inner,
		mu:    &sync.RWMutex{},
		m:     make(map[cacheKey][]mail.LetterSummary),
	}
}

func (mlr *memLettersRepo) List(mailbox string, skip, take uint32) ([]mail.LetterSummary, error) {
	mlr.mu.RLock()

	key := cacheKey{mailbox: mailbox, skip: skip, take: take}
	letters, ok := mlr.m[key]

	mlr.mu.RUnlock()

	if ok {
		return letters, nil
	}

	mlr.mu.Lock()
	defer mlr.mu.Unlock()

	if cached, ok := mlr.m[key]; ok {
		return cached, nil
	}

	letters, err := mlr.inner.List(mailbox, skip, take)
	if err != nil {
		return nil, err
	}

	mlr.m[key] = letters
	return letters, nil
}

// Body delegates to the wrapped repository. Message sources are intentionally
// not kept in memory: they are held only by the open file handle.
func (mlr *memLettersRepo) Body(mailbox string, uid uint32) ([]byte, error) {
	return mlr.inner.Body(mailbox, uid)
}

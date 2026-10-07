package storage

import (
	"fmt"
	"log/slog"

	"protomorphine/muse/internal/log"
	"protomorphine/muse/internal/mail"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

type lettersRepo struct {
	client *imapclient.Client
}

var _ = mail.LettersRepository((*lettersRepo)(nil))

func NewLettersRepo(client *imapclient.Client) mail.LettersRepository {
	return &lettersRepo{client: client}
}

func (ir *lettersRepo) List(mailbox string, skip, take uint32) ([]mail.LetterSummary, error) {
	const op = "internal.storage.lettersRepo.List"

	selectData, err := ir.client.Select(mailbox, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("%s: error while selecting mailbox '%s': %v", op, mailbox, err)
	}

	letters := make([]mail.LetterSummary, 0, take)
	cnt := selectData.NumMessages

	if cnt == 0 {
		return letters, nil
	}

	slog.Info(
		"getting new page from IMAP server",
		log.Op(op),
		slog.String("mailbox", mailbox),
		slog.Uint64("skip", uint64(skip)),
		slog.Uint64("take", uint64(take)),
	)

	seqSet := imap.SeqSet{}
	seqSet.AddRange(cnt-skip, cnt-skip-take+1)

	fetchOptions := &imap.FetchOptions{Flags: true, Envelope: true, UID: true, RFC822Size: true}

	messages, err := ir.client.Fetch(seqSet, fetchOptions).Collect()
	if err != nil {
		return nil, fmt.Errorf("%s: error while fetching messages: %v", op, err)
	}

	for _, msg := range messages {
		letter := toLetter(msg)
		letters = append(letters, letter)
	}

	return letters, nil
}

func toLetter(msg *imapclient.FetchMessageBuffer) mail.LetterSummary {
	from := ""

	if len(msg.Envelope.From) != 0 {
		from = msg.Envelope.From[0].Addr()
	}

	to := make([]mail.Address, 0, len(msg.Envelope.To))

	for _, addr := range msg.Envelope.To {
		to = append(to, mail.NewAddress(addr.Addr()))
	}

	return mail.NewSummary(uint32(msg.UID), to, mail.NewAddress(from), msg.Envelope.Date, msg.Envelope.Subject, msg.RFC822Size)
}

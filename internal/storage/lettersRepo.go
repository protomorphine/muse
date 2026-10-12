package storage

import (
	"fmt"
	"log/slog"
	"sync"

	"protomorphine/muse/internal/log"
	"protomorphine/muse/internal/mail"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

type lettersRepo struct {
	client *imapclient.Client

	// mu serializes commands that depend on the selected mailbox. The selected
	// mailbox is connection state and this client is shared, while go-fuse
	// serves filesystem requests concurrently.
	mu sync.Mutex
}

var _ = mail.LettersRepository((*lettersRepo)(nil))

func NewLettersRepo(client *imapclient.Client) mail.LettersRepository {
	return &lettersRepo{client: client}
}

func (ir *lettersRepo) List(mailbox string, skip, take uint32) ([]mail.LetterSummary, error) {
	const op = "internal.storage.lettersRepo.List"

	ir.mu.Lock()
	defer ir.mu.Unlock()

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

// Body fetches the whole message source of a single letter by its UID.
//
// The message is fetched with BODY.PEEK[], so reading a letter never sets the
// \Seen flag on the server.
func (ir *lettersRepo) Body(mailbox string, uid uint32) ([]byte, error) {
	const op = "internal.storage.lettersRepo.Body"

	ir.mu.Lock()
	defer ir.mu.Unlock()

	slog.Info(
		"getting letter body from IMAP server",
		log.Op(op),
		slog.String("mailbox", mailbox),
		slog.Uint64("uid", uint64(uid)),
	)

	if _, err := ir.client.Select(mailbox, nil).Wait(); err != nil {
		return nil, fmt.Errorf("%s: error while selecting mailbox '%s': %v", op, mailbox, err)
	}

	section := &imap.FetchItemBodySection{Specifier: imap.PartSpecifierNone, Peek: true}

	// Fetch needs a NumSet *value* — imapwire.NumSetKind panics on a pointer.
	uidSet := imap.UIDSetNum(imap.UID(uid))

	fetchOptions := &imap.FetchOptions{BodySection: []*imap.FetchItemBodySection{section}}

	messages, err := ir.client.Fetch(uidSet, fetchOptions).Collect()
	if err != nil {
		return nil, fmt.Errorf("%s: error while fetching message body for UID %d: %v", op, uid, err)
	}

	if len(messages) == 0 {
		return nil, fmt.Errorf("%s: message with UID %d is gone from mailbox '%s': %w", op, uid, mailbox, mail.ErrLetterNotFound)
	}

	body := messages[0].FindBodySection(section)
	if body == nil {
		// The message is there but the server reported no bytes for it, so the
		// letter is an empty file rather than a missing one.
		slog.Warn(
			"IMAP server reported no body bytes for an existing message",
			log.Op(op),
			slog.String("mailbox", mailbox),
			slog.Uint64("uid", uint64(uid)),
		)

		body = []byte{}
	}

	slog.Info(
		"letter body received",
		log.Op(op),
		slog.String("mailbox", mailbox),
		slog.Uint64("uid", uint64(uid)),
		slog.Int("bytes", len(body)),
	)

	return body, nil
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

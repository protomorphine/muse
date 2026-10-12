package mail

import (
	"fmt"
)

type EmailService struct {
	lettersRepo   LettersRepository
	mailboxesRepo MailboxesRepository
}

func NewEmailService(lettersRepo LettersRepository, mailboxesRepo MailboxesRepository) *EmailService {
	return &EmailService{lettersRepo: lettersRepo, mailboxesRepo: mailboxesRepo}
}

func (es *EmailService) List(mailbox string, skip, take uint32) ([]LetterSummary, error) {
	const op = "internal.mail.EmailService.List"

	if mailbox == "" {
		return nil, fmt.Errorf("%s: error while getting emails: mailbox parameter shouldn't be empty", op)
	}

	lettes, err := es.lettersRepo.List(mailbox, skip, take)
	if err != nil {
		return nil, fmt.Errorf("%s: error while getting inbox emails: %e", op, err)
	}

	return lettes, nil
}

// Body returns the raw message source of the letter identified by uid in
// mailbox. Fetching the source doesn't mark the letter as seen.
func (es *EmailService) Body(mailbox string, uid uint32) ([]byte, error) {
	const op = "internal.mail.EmailService.Body"

	if mailbox == "" {
		return nil, fmt.Errorf("%s: error while getting letter body: mailbox parameter shouldn't be empty", op)
	}

	body, err := es.lettersRepo.Body(mailbox, uid)
	if err != nil {
		return nil, fmt.Errorf("%s: error while getting letter body: %w", op, err)
	}

	return body, nil
}

func (es *EmailService) Mailboxes() ([]MailboxEntry, error) {
	const op = "internal.mail.EmailService.Mailboxes"

	mailboxes, err := es.mailboxesRepo.Mailboxes()
	if err != nil {
		return nil, fmt.Errorf("%s: error while getting available mailboxes: %e", op, err)
	}

	return mailboxes, nil
}

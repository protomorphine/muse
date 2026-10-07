package mail

type LettersRepository interface {
	List(mailbox string, skip, take uint32) ([]LetterSummary, error)
}

type MailboxesRepository interface {
	Mailboxes() ([]MailboxEntry, error)
}

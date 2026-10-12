package mail

type LettersRepository interface {
	List(mailbox string, skip, take uint32) ([]LetterSummary, error)
	Body(mailbox string, uid uint32) ([]byte, error)
}

type MailboxesRepository interface {
	Mailboxes() ([]MailboxEntry, error)
}

package mail

import (
	"time"
)

const EmptyAddress Address = Address("<empty>")

type Address string

func NewAddress(addr string) Address {
	if addr == "" {
		return EmptyAddress
	}

	return Address(addr)
}

type LetterSummary struct {
	id      uint32
	to      []Address
	from    Address
	date    time.Time
	subject string
	size    int64
}

func NewSummary(
	id uint32,
	to []Address,
	from Address,
	date time.Time,
	subject string,
	size int64,
) LetterSummary {
	return LetterSummary{
		id:      id,
		to:      to,
		from:    from,
		date:    date,
		subject: subject,
		size:    size,
	}
}

func (ls LetterSummary) ID() uint32 { return ls.id }

func (ls LetterSummary) To() []Address { return ls.to }

func (ls LetterSummary) From() Address { return ls.from }

func (ls LetterSummary) Date() time.Time { return ls.date }

func (ls LetterSummary) Subject() string { return ls.subject }

func (ls LetterSummary) Size() int64 { return ls.size }

type MailboxEntry struct {
	name string
	totalMessages, unreadMessages int32
}

func NewMailboxEntry(name string, totalMessages, unreadMessages int32) MailboxEntry {
	return MailboxEntry{name: name, totalMessages: totalMessages, unreadMessages: unreadMessages}
}

func (me MailboxEntry) Name() string { return me.name }
func (me MailboxEntry) TotalMessages() int32  { return me.totalMessages }
func (me MailboxEntry) UnreadMessages() int32  { return me.unreadMessages }

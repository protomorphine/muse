package mail

import "errors"

// ErrLetterNotFound means the requested message is not present in the mailbox
// on the server anymore.
var ErrLetterNotFound = errors.New("letter not found")

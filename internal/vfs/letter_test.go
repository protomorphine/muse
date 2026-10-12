package vfs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"protomorphine/muse/internal/mail"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

const (
	testMailbox = "Inbox"
	testUID     = uint32(42)
)

var testBody = []byte("From: alice@example.com\r\nSubject: hi\r\n\r\nhello muse\r\n")

// fakeLettersRepo is an in-memory mail.LettersRepository serving a single body.
// mu guards the record of the last call: through a mounted filesystem the FUSE
// server writes it from its own goroutine.
type fakeLettersRepo struct {
	mu      sync.Mutex
	body    []byte
	err     error
	mailbox string
	uid     uint32
	calls   int
}

// lastCall reports what the most recent Body call carried.
func (f *fakeLettersRepo) lastCall() (mailbox string, uid uint32, calls int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.mailbox, f.uid, f.calls
}

var _ = mail.LettersRepository((*fakeLettersRepo)(nil))

func (f *fakeLettersRepo) List(mailbox string, skip, take uint32) ([]mail.LetterSummary, error) {
	return []mail.LetterSummary{newTestLetter()}, nil
}

func (f *fakeLettersRepo) Body(mailbox string, uid uint32) ([]byte, error) {
	f.mu.Lock()
	f.calls++
	f.mailbox = mailbox
	f.uid = uid
	f.mu.Unlock()

	if f.err != nil {
		return nil, f.err
	}

	return f.body, nil
}

func newTestLetter() mail.LetterSummary {
	return mail.NewSummary(testUID, nil, mail.NewAddress("alice@example.com"), time.Unix(1700000000, 0), "hi", int64(len(testBody)))
}

func newLetterNode(repo mail.LettersRepository) *letterNode {
	return &letterNode{
		mailbox: testMailbox,
		ms:      mail.NewEmailService(repo, nil),
		letter:  newTestLetter(),
	}
}

func TestLetterNodeOpenFetchesOnceByUID(t *testing.T) {
	repo := &fakeLettersRepo{body: testBody}
	ln := newLetterNode(repo)

	fh, fuseFlags, errno := ln.Open(context.Background(), 0)
	if errno != 0 {
		t.Fatalf("Open errno = %v, want 0", errno)
	}

	if fh == nil {
		t.Fatal("Open returned no handle")
	}

	if fuseFlags != 0 {
		t.Errorf("Open fuseFlags = %#x, want 0 — nothing is memoized across opens", fuseFlags)
	}

	if repo.calls != 1 {
		t.Errorf("Body calls = %d, want 1", repo.calls)
	}

	if repo.mailbox != testMailbox {
		t.Errorf("Body mailbox = %q, want %q", repo.mailbox, testMailbox)
	}

	if repo.uid != testUID {
		t.Errorf("Body uid = %d, want %d", repo.uid, testUID)
	}
}

// TestLetterNodeReadDoesNotRefetch locks the "one open, one fetch" decision:
// reading a letter through several requests must not re-download the body.
func TestLetterNodeReadDoesNotRefetch(t *testing.T) {
	repo := &fakeLettersRepo{body: testBody}
	ln := newLetterNode(repo)

	fh, _, errno := ln.Open(context.Background(), 0)
	if errno != 0 {
		t.Fatalf("Open errno = %v, want 0", errno)
	}

	reads := 0

	for off := int64(0); off < int64(len(testBody)); off += 3 {
		if _, errno := ln.Read(context.Background(), fh, make([]byte, 3), off); errno != 0 {
			t.Fatalf("Read at offset %d errno = %v, want 0", off, errno)
		}

		reads++
	}

	if repo.calls != 1 {
		t.Errorf("Body calls = %d after %d reads, want 1", repo.calls, reads)
	}
}

func TestLetterNodeRead(t *testing.T) {
	longBody := bytes.Repeat([]byte("0123456789"), 7)

	tests := []struct {
		name      string
		body      []byte
		offset    int64
		destSize  int
		want      []byte
		wantErrno syscall.Errno
	}{
		{
			name: "whole body",
			body: testBody,
			want: testBody,
		},
		{
			name:     "head -c 100 equivalent",
			body:     testBody,
			destSize: 100,
			want:     testBody,
		},
		{
			name:     "dest smaller than body",
			body:     testBody,
			destSize: 5,
			want:     testBody[:5],
		},
		{
			name:     "read with offset",
			body:     testBody,
			offset:   4,
			destSize: 6,
			want:     testBody[4:10],
		},
		{
			name:     "tail slice at end of body",
			body:     longBody,
			offset:   int64(len(longBody) - 4),
			destSize: 4096,
			want:     longBody[len(longBody)-4:],
		},
		{
			name:     "read exactly at EOF serves nothing",
			body:     testBody,
			offset:   int64(len(testBody)),
			destSize: 128,
		},
		{
			name:     "read past EOF serves nothing",
			body:     testBody,
			offset:   int64(len(testBody)) + 17,
			destSize: 128,
		},
		{
			name:     "empty body serves nothing",
			body:     []byte{},
			destSize: 128,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeLettersRepo{body: tc.body}
			ln := newLetterNode(repo)

			fh, _, errno := ln.Open(context.Background(), 0)
			if errno != 0 {
				t.Fatalf("Open errno = %v, want 0", errno)
			}

			destSize := tc.destSize
			if destSize == 0 {
				destSize = len(tc.body)
			}

			got, errno := readChunk(ln, fh, destSize, tc.offset)
			if errno != tc.wantErrno {
				t.Fatalf("Read errno = %v, want %v", errno, tc.wantErrno)
			}

			if !bytes.Equal(got, tc.want) {
				t.Errorf("Read = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLetterNodeOpenErrno(t *testing.T) {
	tests := []struct {
		name         string
		emptyMailbox bool
		repoErr      error
		wantErrno    syscall.Errno
		wantHandle   bool
	}{
		{
			name:       "gone letter serves ENODATA",
			repoErr:    fmt.Errorf("select: %w", mail.ErrLetterNotFound),
			wantErrno:  syscall.ENODATA,
			wantHandle: false,
		},
		{
			name:       "bare sentinel serves ENODATA",
			repoErr:    mail.ErrLetterNotFound,
			wantErrno:  syscall.ENODATA,
			wantHandle: false,
		},
		{
			name:       "server failure serves EBADMSG",
			repoErr:    errors.New("connection reset by peer"),
			wantErrno:  syscall.EBADMSG,
			wantHandle: false,
		},
		{
			name:         "empty mailbox name serves EBADMSG",
			emptyMailbox: true,
			wantErrno:    syscall.EBADMSG,
			wantHandle:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeLettersRepo{body: testBody, err: tc.repoErr}
			ln := newLetterNode(repo)

			if tc.emptyMailbox {
				ln.mailbox = ""
			}

			fh, _, errno := ln.Open(context.Background(), 0)
			if errno != tc.wantErrno {
				t.Fatalf("Open errno = %v, want %v", errno, tc.wantErrno)
			}

			if got := fh != nil; got != tc.wantHandle {
				t.Errorf("Open handle present = %v, want %v", got, tc.wantHandle)
			}
		})
	}
}

// TestLetterNodeReadMatchesRepoBytes mirrors the acceptance criterion: the
// bytes served through the handle equal what the repository reported.
func TestLetterNodeReadMatchesRepoBytes(t *testing.T) {
	repo := &fakeLettersRepo{body: testBody}
	ln := newLetterNode(repo)

	fh, _, errno := ln.Open(context.Background(), 0)
	if errno != 0 {
		t.Fatalf("Open errno = %v, want 0", errno)
	}

	var got []byte

	for off := int64(0); ; off += 7 {
		chunk, errno := readChunk(ln, fh, 7, off)
		if errno != 0 {
			t.Fatalf("Read errno = %v, want 0", errno)
		}

		if len(chunk) == 0 {
			break
		}

		got = append(got, chunk...)
	}

	if !bytes.Equal(got, testBody) {
		t.Errorf("reassembled read = %q, want %q", got, testBody)
	}
}

func TestLetterNodeReleaseDropsBody(t *testing.T) {
	repo := &fakeLettersRepo{body: testBody}
	ln := newLetterNode(repo)

	fh, _, errno := ln.Open(context.Background(), 0)
	if errno != 0 {
		t.Fatalf("Open errno = %v, want 0", errno)
	}

	if errno := ln.Release(context.Background(), fh); errno != 0 {
		t.Fatalf("Release errno = %v, want 0", errno)
	}

	handle, ok := fh.(*letterHandle)
	if !ok {
		t.Fatalf("handle is %T, want *letterHandle", fh)
	}

	if handle.data != nil {
		t.Errorf("Release kept %d body bytes", len(handle.data))
	}
}

func TestLetterNodeReadWithForeignHandle(t *testing.T) {
	ln := newLetterNode(&fakeLettersRepo{body: testBody})

	if _, errno := ln.Read(context.Background(), nil, make([]byte, 8), 0); errno != syscall.EBADMSG {
		t.Errorf("Read without a handle errno = %v, want %v", errno, syscall.EBADMSG)
	}
}

func TestLetterNodeGetattrUnchanged(t *testing.T) {
	ln := newLetterNode(&fakeLettersRepo{body: testBody})

	var out fuse.AttrOut
	if errno := ln.Getattr(context.Background(), nil, &out); errno != 0 {
		t.Fatalf("Getattr errno = %v, want 0", errno)
	}

	if want := uint32(fuse.S_IFREG | 0o440); out.Mode != want {
		t.Errorf("Mode = %#o, want %#o", out.Mode, want)
	}

	if out.Size != uint64(len(testBody)) {
		t.Errorf("Size = %d, want %d (RFC 822 size)", out.Size, len(testBody))
	}
}

// TestLetterNodeServerSizeExceedsBody locks the documented behaviour for servers
// whose reported RFC 822 size is larger than the body they transfer (mail.ru):
// the bytes stay exact and the missing tail simply reads as EOF.
func TestLetterNodeServerSizeExceedsBody(t *testing.T) {
	letter := mail.NewSummary(testUID, nil, mail.NewAddress("alice@example.com"),
		time.Unix(1700000000, 0), "hi", int64(len(testBody))+4096)

	ln := &letterNode{
		mailbox: testMailbox,
		ms:      mail.NewEmailService(&fakeLettersRepo{body: testBody}, nil),
		letter:  letter,
	}

	var out fuse.AttrOut
	if errno := ln.Getattr(context.Background(), nil, &out); errno != 0 {
		t.Fatalf("Getattr errno = %v, want 0", errno)
	}

	if out.Size != uint64(len(testBody))+4096 {
		t.Errorf("Size = %d, want the size the server reported", out.Size)
	}

	fh, _, errno := ln.Open(context.Background(), 0)
	if errno != 0 {
		t.Fatalf("Open errno = %v, want 0", errno)
	}

	var got []byte

	for off := int64(0); ; off += 512 {
		chunk, errno := readChunk(ln, fh, 512, off)
		if errno != 0 {
			t.Fatalf("Read errno = %v, want 0", errno)
		}

		if len(chunk) == 0 {
			break
		}

		got = append(got, chunk...)
	}

	if !bytes.Equal(got, testBody) {
		t.Errorf("reassembled read = %q, want %q", got, testBody)
	}

	chunk, errno := readChunk(ln, fh, 100, int64(out.Size)-100)
	if errno != 0 {
		t.Fatalf("Read at the reported end errno = %v, want 0", errno)
	}

	if len(chunk) != 0 {
		t.Errorf("Read at the reported end served %d bytes, want none", len(chunk))
	}
}

// TestLetterNodeOpenRejectsWriteFlags keeps a write-open from downloading the
// message first: the filesystem is read-only, so the answer is EROFS and no
// IMAP traffic at all.
func TestLetterNodeOpenRejectsWriteFlags(t *testing.T) {
	tests := []struct {
		name  string
		flags uint32
	}{
		{"O_WRONLY|O_TRUNC|O_CREAT", syscall.O_WRONLY | syscall.O_TRUNC | syscall.O_CREAT},
		{"O_RDWR", syscall.O_RDWR},
		{"O_RDONLY passes", syscall.O_RDONLY},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeLettersRepo{body: testBody}
			ln := newLetterNode(repo)

			fh, _, errno := ln.Open(context.Background(), tc.flags)

			want := syscall.EROFS
			if tc.flags&syscall.O_ACCMODE == syscall.O_RDONLY {
				want = 0
			}

			if errno != want {
				t.Errorf("Open errno = %v, want %v", errno, want)
			}

			if want != 0 && fh != nil {
				t.Errorf("Open served a handle for a write flag")
			}

			if got := repo.calls; want != 0 && got != 0 {
				t.Errorf("Body calls = %d, want 0 — a read-only open must not fetch", got)
			}
		})
	}
}

// TestLetterNodeReadAfterReleaseServesEBADMSG locks the design rule that a
// handle which no longer owns bytes fails instead of reading as clean EOF.
func TestLetterNodeReadAfterReleaseServesEBADMSG(t *testing.T) {
	repo := &fakeLettersRepo{body: testBody}
	ln := newLetterNode(repo)

	fh, _, errno := ln.Open(context.Background(), 0)
	if errno != 0 {
		t.Fatalf("Open errno = %v, want 0", errno)
	}

	if errno := ln.Release(context.Background(), fh); errno != 0 {
		t.Fatalf("Release errno = %v, want 0", errno)
	}

	if _, errno := readChunk(ln, fh, 8, 0); errno != syscall.EBADMSG {
		t.Errorf("Read after Release errno = %v, want %v", errno, syscall.EBADMSG)
	}
}

// TestLetterNodeOpenFailureLogsOp covers the logging half of AC #3.
func TestLetterNodeOpenFailureLogsOp(t *testing.T) {
	wanted := slog.Default().Handler()
	defer slog.SetDefault(slog.New(wanted))

	var logs strings.Builder
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))

	repo := &fakeLettersRepo{err: errors.New("connection reset by peer")}
	ln := newLetterNode(repo)

	if _, _, errno := ln.Open(context.Background(), 0); errno != syscall.EBADMSG {
		t.Fatalf("Open errno = %v, want %v", errno, syscall.EBADMSG)
	}

	line := logs.String()
	for _, want := range []string{"op=internal.vfs.letterNode.Open", "mailbox=Inbox", "uid=42", "err="} {
		if !strings.Contains(line, want) {
			t.Errorf("log line missing %q; got:\n%s", want, line)
		}
	}
}

func readChunk(ln *letterNode, fh fs.FileHandle, size int, off int64) ([]byte, syscall.Errno) {
	res, errno := ln.Read(context.Background(), fh, make([]byte, size), off)
	if errno != 0 {
		return nil, errno
	}

	if res == nil {
		return nil, 0
	}

	got, status := res.Bytes(make([]byte, res.Size()))
	if status != 0 {
		return nil, syscall.Errno(status)
	}

	return got, 0
}

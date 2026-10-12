package vfs

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"protomorphine/muse/internal/config"
	"protomorphine/muse/internal/mail"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

// fakeMailboxesRepo serves one mailbox so the tree can be mounted offline.
type fakeMailboxesRepo struct{}

var _ = mail.MailboxesRepository((*fakeMailboxesRepo)(nil))

func (fakeMailboxesRepo) Mailboxes() ([]mail.MailboxEntry, error) {
	return []mail.MailboxEntry{mail.NewMailboxEntry("INBOX", 1, 0)}, nil
}

// mountedLetter mounts the filesystem over a fake repository and returns the
// path of the single letter plus the repository the read must go through.
//
// It skips the test where FUSE is unavailable: this covers the seam between
// Lookup, Open and Read, which needs a real kernel round trip.
func mountedLetter(t *testing.T) (string, *fakeLettersRepo) {
	t.Helper()

	if _, err := exec.LookPath("fusermount3"); err != nil {
		t.Skipf("fusermount3 missing: %v", err)
	}

	repo := &fakeLettersRepo{body: testBody}
	svc := mail.NewEmailService(repo, fakeMailboxesRepo{})
	root := NewMailbox(svc, &config.PagedInboxSettings{PageSize: 10})

	dir := t.TempDir()

	server, err := fs.Mount(dir, root, &fs.Options{
		MountOptions: fuse.MountOptions{SingleThreaded: true, Name: "musetest"},
	})
	if err != nil {
		t.Skipf("cannot mount in this environment: %v", err)
	}

	t.Cleanup(func() { _ = server.Unmount() })

	// The mailbox directory name carries its counters, so it is found by prefix.
	roots, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read mountpoint: %v", err)
	}

	var mailboxDir string

	for _, e := range roots {
		if e.IsDir() && strings.HasPrefix(e.Name(), "INBOX") {
			mailboxDir = filepath.Join(dir, e.Name())

			break
		}
	}

	if mailboxDir == "" {
		t.Fatalf("no INBOX directory in mountpoint, got %v", roots)
	}

	names, err := os.ReadDir(mailboxDir)
	if err != nil {
		t.Fatalf("read mailbox dir: %v", err)
	}

	letter := -1

	for i, name := range names {
		if strings.HasSuffix(name.Name(), ".eml") {
			letter = i

			break
		}
	}

	if letter < 0 {
		t.Fatalf("no letter file in %v", names)
	}

	return filepath.Join(mailboxDir, names[letter].Name()), repo
}

// TestMountedLetterReadServesSource proves the acceptance criterion through the
// kernel: cat gets the exact bytes, the size in stat matches what is served, and
// reads at an offset work.
func TestMountedLetterReadServesSource(t *testing.T) {
	path, repo := mountedLetter(t)

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	if string(got) != string(testBody) {
		t.Errorf("read = %q, want %q", got, testBody)
	}

	mailbox, uid, _ := repo.lastCall()

	if mailbox != "INBOX" {
		t.Errorf("fetched from mailbox %q, want INBOX — Lookup must pass the page mailbox", mailbox)
	}

	if uid != testUID {
		t.Errorf("fetched uid %d, want %d", uid, testUID)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}

	if info.Size() != int64(len(testBody)) {
		t.Errorf("stat size = %d, want %d", info.Size(), len(testBody))
	}

	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	buf := make([]byte, 5)

	if _, err := f.ReadAt(buf, 4); err != nil {
		t.Fatalf("ReadAt: %v", err)
	}

	if err := f.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if string(buf) != string(testBody[4:9]) {
		t.Errorf("ReadAt = %q, want %q", buf, testBody[4:9])
	}
}

// TestMountedLetterWriteIsRefused checks that a write-open fails before any
// message is pulled over the network.
func TestMountedLetterWriteIsRefused(t *testing.T) {
	path, repo := mountedLetter(t)

	_, _, before := repo.lastCall()

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0o644)
	if err == nil {
		_, writeErr := f.Write([]byte("x"))

		_ = f.Close()

		t.Fatalf("write-open accepted (write err = %v), want EROFS", writeErr)
	}

	if !errors.Is(err, syscall.EROFS) {
		t.Errorf("write-open error = %v, want EROFS", err)
	}

	if _, _, calls := repo.lastCall(); calls != before {
		t.Errorf("Body calls = %d, want %d — a refused open must not fetch", calls, before)
	}
}

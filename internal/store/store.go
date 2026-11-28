// Package store reads MailMate's on-disk message store. It never writes to it.
//
// MailMate keeps a copy of each downloaded message as an .eml file:
//
//	<root>/Messages.noindex/IMAP/<account>/<mailbox>.mailbox/Messages/<uid>.eml
//
// and IMAP flags (\Seen, user keywords used as tags) in a header database:
//
//	<root>/Database.noindex/Headers/#flags.cache (+ .offsets)
package store

import (
	"os"
	"path/filepath"
	"time"
)

// Store is a read-only view of one MailMate data directory.
type Store struct {
	Root string // e.g. ~/Library/Application Support/MailMate
}

// DefaultRoot returns $MAILMATE_DIR, or MailMate's standard data directory.
func DefaultRoot() string {
	if dir := os.Getenv("MAILMATE_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Application Support", "MailMate")
}

// Open returns a Store for root. It checks that the message folder exists.
func Open(root string) (*Store, error) {
	s := &Store{Root: root}
	if _, err := os.Stat(s.imapRoot()); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) imapRoot() string { return filepath.Join(s.Root, "Messages.noindex", "IMAP") }
func (s *Store) headersDB() string {
	return filepath.Join(s.Root, "Database.noindex", "Headers")
}
func (s *Store) tagsPlist() string { return filepath.Join(s.Root, "Tags.plist") }

// Message is the header summary of one .eml file. A message stored in several
// mailboxes (Gmail's All Mail plus a label) has one Message per file.
type Message struct {
	Path      string
	Account   string // account directory name, e.g. "name%40example.com@imap.example.com"
	Mailbox   string // e.g. "INBOX" or "Archive/2024"
	MessageID string // with angle brackets
	Subject   string
	From      string
	To        string
	Cc        string
	DateRaw   string
	Time      time.Time // zero if the Date header could not be parsed
	HasTime   bool
	Size      int64

	ListID          string
	ListUnsubscribe bool

	// From MailMate's flags database. KnownFlags is false when the database
	// has no entry for the Message-ID; Seen and Flagged are then unknown.
	KnownFlags bool
	Seen       bool
	Flagged    bool
	Answered   bool
	Tags       []string // display names of MailMate tags

	keywordsHeader string // .eml Keywords header, used only without a flags database
}

// URL returns the message:// URL MailMate uses for this message.
func (m *Message) URL() string { return MessageIDToURL(m.MessageID) }

// IsList reports whether the message came from a mailing list or newsletter.
func (m *Message) IsList() bool { return m.ListID != "" || m.ListUnsubscribe }

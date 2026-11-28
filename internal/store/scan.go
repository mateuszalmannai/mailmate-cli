package store

import (
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Load reads the headers of every .eml file in the store, in parallel, and
// adds read state and tags from MailMate's database. Files that cannot be read
// or have no Message-ID are skipped.
func (s *Store) Load() ([]*Message, error) {
	root := s.imapRoot()
	paths := make(chan string, 1024)
	results := make(chan *Message, 1024)

	var wg sync.WaitGroup
	for range runtime.NumCPU() * 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range paths {
				if m := s.readMessage(root, p); m != nil {
					results <- m
				}
			}
		}()
	}

	var walkErr error
	go func() {
		walkErr = walkEML(root, func(p string) { paths <- p })
		close(paths)
		wg.Wait()
		close(results)
	}()

	var msgs []*Message
	for m := range results {
		msgs = append(msgs, m)
	}
	if walkErr != nil {
		return nil, walkErr
	}
	if err := s.annotate(msgs); err != nil {
		return nil, err
	}
	return msgs, nil
}

// walkEML calls fn for each <account>/.../<name>.mailbox/Messages/*.eml file
// under root. Hidden files are skipped.
func walkEML(root string, fn func(string)) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil // an unreadable folder is skipped
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".eml") || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		dir := filepath.Dir(p)
		if filepath.Base(dir) == "Messages" && strings.HasSuffix(filepath.Dir(dir), ".mailbox") && d.Type().IsRegular() {
			fn(p)
		}
		return nil
	})
}

func (s *Store) readMessage(root, p string) *Message {
	h, err := readHeaders(p)
	if err != nil && len(h) == 0 {
		return nil
	}
	mid := strings.TrimSpace(decodeHeader(h["message-id"]))
	if mid == "" {
		return nil
	}
	account, mailbox := accountMailbox(root, p)
	m := &Message{
		Path:            p,
		Account:         account,
		Mailbox:         mailbox,
		MessageID:       mid,
		Subject:         decodeHeader(h["subject"]),
		From:            decodeHeader(h["from"]),
		To:              decodeHeader(h["to"]),
		Cc:              decodeHeader(h["cc"]),
		DateRaw:         h["date"],
		ListID:          decodeHeader(h["list-id"]),
		ListUnsubscribe: h["list-unsubscribe"] != "",
		keywordsHeader:  h["keywords"],
	}
	m.Time, m.HasTime = ParseDate(m.DateRaw)
	if info, err := fileInfo(p); err == nil {
		m.Size = info
	}
	return m
}

// accountMailbox derives the account directory name and the mailbox name
// ("Archive/2024" for Archive.mailbox/2024.mailbox) from an .eml path.
func accountMailbox(root, p string) (string, string) {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return "", ""
	}
	parts := strings.Split(rel, string(filepath.Separator))
	var mailbox []string
	for _, part := range parts[1:] {
		if part == "Messages" {
			break
		}
		if name, ok := strings.CutSuffix(part, ".mailbox"); ok {
			mailbox = append(mailbox, name)
		}
	}
	return parts[0], strings.Join(mailbox, "/")
}

// annotate sets read state and tags from MailMate's flags database. Tags are
// the flags that match a keyword in Tags.plist, compared without case
// (Fastmail lowercases keywords). Without any flags database, tags come from
// the .eml Keywords header.
func (s *Store) annotate(msgs []*Message) error {
	flags, err := s.readFlags()
	if err != nil {
		return err
	}
	tags, err := s.Tags()
	if err != nil {
		return err
	}
	byKeyword := map[string]string{}
	for _, t := range tags {
		byKeyword[strings.ToLower(t.Keyword)] = t.Name
	}
	for _, m := range msgs {
		f, ok := flags[m.MessageID]
		if len(flags) == 0 {
			m.Tags = parseKeywords(m.keywordsHeader)
			continue
		}
		m.KnownFlags = ok
		seenTag := map[string]bool{}
		for _, flag := range f {
			switch flag {
			case `\Seen`:
				m.Seen = true
			case `\Flagged`:
				m.Flagged = true
			case `\Answered`:
				m.Answered = true
			default:
				if name, ok := byKeyword[strings.ToLower(flag)]; ok && !seenTag[name] {
					seenTag[name] = true
					m.Tags = append(m.Tags, name)
				}
			}
		}
	}
	return nil
}

// MailboxNames returns (account, mailbox) for every mailbox folder that has a
// Messages folder, including empty ones.
func (s *Store) MailboxNames() ([][2]string, error) {
	root := s.imapRoot()
	var out [][2]string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if d.Name() == "Messages" && strings.HasSuffix(filepath.Dir(p), ".mailbox") {
			account, mailbox := accountMailbox(root, filepath.Join(p, "x.eml"))
			out = append(out, [2]string{account, mailbox})
			return filepath.SkipDir
		}
		return nil
	})
	return out, err
}

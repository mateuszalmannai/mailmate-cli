package store

import (
	"cmp"
	"os"
	"slices"
	"strings"
	"time"
)

func fileInfo(p string) (int64, error) {
	info, err := os.Stat(p)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// Filter selects messages. Empty fields match everything. String filters are
// case-insensitive substrings, except Tag, which must equal a tag name.
type Filter struct {
	Query   string // subject, from, to or cc; with Body, also the body text
	Body    bool
	From    string
	Account string // account directory name or email address
	Mailbox string
	Tag     string
	Since   time.Time // inclusive
	Before  time.Time // exclusive
	Unread  bool      // only messages MailMate knows are unread
	Flagged bool
	List    bool // only mailing-list mail (List-Id or List-Unsubscribe)
}

// matchHeaders applies every filter except Query.
func (f *Filter) matchHeaders(m *Message) bool {
	if f.Account != "" && !AccountMatches(f.Account, m.Account) {
		return false
	}
	if f.Mailbox != "" && !containsFold(m.Mailbox, f.Mailbox) {
		return false
	}
	if f.From != "" && !containsFold(m.From, f.From) {
		return false
	}
	if f.Tag != "" && !slices.ContainsFunc(m.Tags, func(t string) bool { return strings.EqualFold(t, f.Tag) }) {
		return false
	}
	if f.Unread && (!m.KnownFlags || m.Seen) {
		return false
	}
	if f.Flagged && !m.Flagged {
		return false
	}
	if f.List && !m.IsList() {
		return false
	}
	if !f.Since.IsZero() || !f.Before.IsZero() {
		if !m.HasTime {
			return false
		}
		if !f.Since.IsZero() && m.Time.Before(f.Since) {
			return false
		}
		if !f.Before.IsZero() && !m.Time.Before(f.Before) {
			return false
		}
	}
	return true
}

func (f *Filter) matchQuery(m *Message) bool {
	if f.Query == "" {
		return true
	}
	q := strings.ToLower(f.Query)
	return strings.Contains(strings.ToLower(m.Subject+" "+m.From+" "+m.To+" "+m.Cc), q)
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// SortNewest sorts messages newest first; undated messages go last.
func SortNewest(msgs []*Message) {
	slices.SortStableFunc(msgs, func(a, b *Message) int {
		switch {
		case a.HasTime && b.HasTime:
			return b.Time.Compare(a.Time)
		case a.HasTime:
			return -1
		case b.HasTime:
			return 1
		}
		return 0
	})
}

// Select returns the messages that pass every filter except a body search,
// newest first.
func Select(msgs []*Message, f Filter) []*Message {
	var out []*Message
	for _, m := range msgs {
		if f.matchHeaders(m) {
			out = append(out, m)
		}
	}
	SortNewest(out)
	return out
}

// Search returns up to limit messages matching f, newest first. With f.Body,
// a message whose headers miss the query is read from disk and its text
// searched, so narrow body searches with other filters.
func Search(msgs []*Message, f Filter, limit int) []*Message {
	var out []*Message
	for _, m := range Select(msgs, f) {
		if limit > 0 && len(out) >= limit {
			break
		}
		if !f.matchQuery(m) {
			if !f.Body || !bodyContains(m.Path, f.Query) {
				continue
			}
		}
		out = append(out, m)
	}
	return out
}

// Find returns every copy of the message with this Message-ID, newest file
// first. The first one is outside All Mail when such a copy exists.
func Find(msgs []*Message, messageID string) []*Message {
	var out []*Message
	for _, m := range msgs {
		if m.MessageID == messageID {
			out = append(out, m)
		}
	}
	slices.SortStableFunc(out, func(a, b *Message) int {
		return cmp.Compare(isAllMail(a.Mailbox), isAllMail(b.Mailbox))
	})
	return out
}

func isAllMail(mailbox string) int {
	if strings.Contains(strings.ToLower(mailbox), "all mail") {
		return 1
	}
	return 0
}

// Dedupe keeps one Message per Message-ID, so a message stored in several
// mailboxes counts once.
func Dedupe(msgs []*Message) []*Message {
	seen := make(map[string]bool, len(msgs))
	var out []*Message
	for _, m := range msgs {
		if !seen[m.MessageID] {
			seen[m.MessageID] = true
			out = append(out, m)
		}
	}
	return out
}

// Mailbox is one MailMate mailbox and the messages stored in it.
type Mailbox struct {
	Account  string `json:"account"`
	Mailbox  string `json:"mailbox"`
	Messages int    `json:"messages"`
	Unread   int    `json:"unread"`
	Bytes    int64  `json:"bytes"`
	Oldest   string `json:"oldest,omitempty"`
	Newest   string `json:"newest,omitempty"`
}

// Mailboxes groups messages by account and mailbox, sorted by name. Every
// name in empty is listed too, with no messages.
func Mailboxes(msgs []*Message, empty [][2]string) []Mailbox {
	type key struct{ account, mailbox string }
	byKey := map[key]*Mailbox{}
	for _, e := range empty {
		byKey[key{e[0], e[1]}] = &Mailbox{Account: e[0], Mailbox: e[1]}
	}
	oldest := map[key]time.Time{}
	newest := map[key]time.Time{}
	for _, m := range msgs {
		k := key{m.Account, m.Mailbox}
		mb := byKey[k]
		if mb == nil {
			mb = &Mailbox{Account: m.Account, Mailbox: m.Mailbox}
			byKey[k] = mb
		}
		mb.Messages++
		mb.Bytes += m.Size
		if m.KnownFlags && !m.Seen {
			mb.Unread++
		}
		if m.HasTime {
			if o, ok := oldest[k]; !ok || m.Time.Before(o) {
				oldest[k] = m.Time
			}
			if n, ok := newest[k]; !ok || m.Time.After(n) {
				newest[k] = m.Time
			}
		}
	}
	var out []Mailbox
	for k, mb := range byKey {
		mb.Account = AccountAddress(mb.Account)
		if t, ok := oldest[k]; ok {
			mb.Oldest = t.Local().Format("2006-01-02")
			mb.Newest = newest[k].Local().Format("2006-01-02")
		}
		out = append(out, *mb)
	}
	slices.SortFunc(out, func(a, b Mailbox) int {
		return cmp.Or(cmp.Compare(a.Account, b.Account), cmp.Compare(a.Mailbox, b.Mailbox))
	})
	return out
}

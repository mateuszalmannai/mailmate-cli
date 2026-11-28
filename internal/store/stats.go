package store

import (
	"cmp"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"
)

// GroupBy names a way to group messages in Stats.
var GroupBy = []string{"sender", "domain", "list", "mailbox", "account", "year", "month", "tag"}

// Group is one row of Stats.
type Group struct {
	Key         string `json:"key"`
	Name        string `json:"name,omitempty"` // sender display name, for --by sender
	Messages    int    `json:"messages"`
	Unread      int    `json:"unread"`
	Flagged     int    `json:"flagged"`
	MailingList int    `json:"mailing_list"` // messages with List-Id or List-Unsubscribe
	Bytes       int64  `json:"bytes"`
	Oldest      string `json:"oldest,omitempty"`
	Newest      string `json:"newest,omitempty"`

	oldest, newest time.Time
}

// Stats groups messages by one of GroupBy and sorts the groups by sortBy
// ("messages", "bytes", "unread" or "newest", or "stale": groups whose latest message is oldest
// come first), largest first. Except for "mailbox" and "account", a message
// stored in several mailboxes counts once.
func Stats(msgs []*Message, by, sortBy string) ([]Group, int, error) {
	if !slices.Contains(GroupBy, by) {
		return nil, 0, fmt.Errorf("unknown grouping %q; use one of %s", by, strings.Join(GroupBy, ", "))
	}
	if by != "mailbox" && by != "account" {
		msgs = Dedupe(msgs)
	}
	groups := map[string]*Group{}
	add := func(key, name string, m *Message) {
		g := groups[key]
		if g == nil {
			g = &Group{Key: key, Name: name}
			groups[key] = g
		}
		g.Messages++
		g.Bytes += m.Size
		if m.KnownFlags && !m.Seen {
			g.Unread++
		}
		if m.Flagged {
			g.Flagged++
		}
		if m.IsList() {
			g.MailingList++
		}
		if m.HasTime {
			if g.oldest.IsZero() || m.Time.Before(g.oldest) {
				g.oldest = m.Time
			}
			if m.Time.After(g.newest) {
				g.newest = m.Time
			}
		}
	}
	for _, m := range msgs {
		switch by {
		case "sender":
			addr, name := Sender(m.From)
			add(addr, name, m)
		case "domain":
			addr, _ := Sender(m.From)
			_, domain, _ := strings.Cut(addr, "@")
			add(domain, "", m)
		case "list":
			add(m.ListID, "", m)
		case "mailbox":
			add(AccountAddress(m.Account)+"/"+m.Mailbox, "", m)
		case "account":
			add(AccountAddress(m.Account), "", m)
		case "year", "month":
			key := ""
			if m.HasTime {
				key = m.Time.Local().Format(map[string]string{"year": "2006", "month": "2006-01"}[by])
			}
			add(key, "", m)
		case "tag":
			if len(m.Tags) == 0 {
				add("", "", m)
			}
			for _, t := range m.Tags {
				add(t, "", m)
			}
		}
	}
	out := make([]Group, 0, len(groups))
	for _, g := range groups {
		if !g.oldest.IsZero() {
			g.Oldest = g.oldest.Local().Format("2006-01-02")
			g.Newest = g.newest.Local().Format("2006-01-02")
		}
		out = append(out, *g)
	}
	less := map[string]func(a, b Group) int{
		"messages": func(a, b Group) int { return cmp.Compare(b.Messages, a.Messages) },
		"bytes":    func(a, b Group) int { return cmp.Compare(b.Bytes, a.Bytes) },
		"unread":   func(a, b Group) int { return cmp.Compare(b.Unread, a.Unread) },
		"newest":   func(a, b Group) int { return b.newest.Compare(a.newest) },
		"stale":    func(a, b Group) int { return a.newest.Compare(b.newest) },
	}[sortBy]
	if less == nil {
		return nil, 0, fmt.Errorf("unknown sort %q; use messages, bytes, unread, newest or stale", sortBy)
	}
	slices.SortFunc(out, func(a, b Group) int { return cmp.Or(less(a, b), cmp.Compare(a.Key, b.Key)) })
	return out, len(msgs), nil
}

// Sender returns the lowercase address and display name of a From header.
// A header that does not parse is returned lowercased as the address.
func Sender(from string) (addr, name string) {
	if a, err := mail.ParseAddress(from); err == nil {
		return strings.ToLower(a.Address), a.Name
	}
	if list, err := mail.ParseAddressList(from); err == nil && len(list) > 0 {
		return strings.ToLower(list[0].Address), list[0].Name
	}
	s := strings.TrimSpace(from)
	if i, j := strings.LastIndex(s, "<"), strings.LastIndex(s, ">"); i >= 0 && j > i {
		return strings.ToLower(strings.TrimSpace(s[i+1 : j])), strings.Trim(strings.TrimSpace(s[:i]), `"`)
	}
	return strings.ToLower(s), ""
}

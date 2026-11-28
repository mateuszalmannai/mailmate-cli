package store

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fixture builds a fake MailMate data folder with two accounts, a flags
// database and Tags.plist.
func fixture(t *testing.T) *Store {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fm := "Messages.noindex/IMAP/alex%40example.com@imap.fastmail.com/"
	gm := "Messages.noindex/IMAP/alex@imap.gmail.com/"

	write(fm+"INBOX.mailbox/Messages/1.eml", "Message-ID: <one@example.com>\r\n"+
		"Subject: =?UTF-8?B?w4RwZmVs?= und Birnen\r\n"+
		"From: Shop News <news@shop.example>\r\n"+
		"To: alex@example.com\r\n"+
		"Date: Tue, 3 Nov 2026 10:00:00 +0100\r\n"+
		"List-Unsubscribe: <mailto:unsub@shop.example>\r\n"+
		"\r\n"+
		"Plain body with a needle.\r\n")
	write(fm+"Archive.mailbox/2024.mailbox/Messages/7.eml", "Message-ID: <two@example.com>\n"+
		"Subject:\n Folded subject\n"+
		"From: friend@people.example\n"+
		"Date: 5 Jan 24 08:30 EST\n"+
		"MIME-Version: 1.0\n"+
		"Content-Type: multipart/alternative; boundary=b\n"+
		"\n--b\nContent-Type: text/html; charset=iso-8859-1\nContent-Transfer-Encoding: quoted-printable\n\n"+
		"<html><style>p{}</style><p>Gr=FC=DFe</p><p>second</p></html>\n--b--\n")
	write(gm+"[Gmail].mailbox/All Mail.mailbox/Messages/3.eml", "Message-ID: <two@example.com>\nSubject: Folded subject\nFrom: friend@people.example\nDate: garbage\n\nbody\n")
	write(gm+"Empty.mailbox/Messages/.keep", "")
	write(gm+"INBOX.mailbox/Messages/9.eml", "Subject: no message id\n\nx\n")

	write("Tags.plist", `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>tags</key><array>
<dict><key>displayName</key><string>To Do</string><key>serverKeyword</key><string>toDo</string></dict>
<dict><key>displayName</key><string>Receipts</string></dict>
</array></dict></plist>`)

	// Internal id 1 → <one@example.com>: read, tagged "todo" (Fastmail lowercases).
	// Internal id 2 → <two@example.com>: unread and flagged.
	writeCache(t, filepath.Join(root, "Database.noindex/Headers"), "#flags", map[uint32]string{1: `\Seen todo`, 2: `\Flagged`})
	writeCache(t, filepath.Join(root, "Database.noindex/Headers"), "message-id", map[uint32]string{1: "<one@example.com>", 2: "<two@example.com>"})
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func writeCache(t *testing.T, dir, name string, values map[uint32]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var data, offsets []byte
	for id, v := range values {
		start := len(data)
		data = append(data, v+"\n"...)
		offsets = binary.LittleEndian.AppendUint32(offsets, id)
		offsets = binary.LittleEndian.AppendUint32(offsets, uint32(start))
		offsets = binary.LittleEndian.AppendUint32(offsets, uint32(len(data)-1))
	}
	if err := os.WriteFile(filepath.Join(dir, name+".cache"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".offsets"), offsets, 0o644); err != nil {
		t.Fatal(err)
	}
}

func byID(t *testing.T, msgs []*Message, mailbox string) *Message {
	t.Helper()
	for _, m := range msgs {
		if m.Mailbox == mailbox {
			return m
		}
	}
	t.Fatalf("no message in %q", mailbox)
	return nil
}

func TestLoad(t *testing.T) {
	msgs, err := fixture(t).Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 {
		t.Fatalf("got %d messages, want 3 (the file without Message-ID is skipped)", len(msgs))
	}
	one := byID(t, msgs, "INBOX")
	if one.Subject != "Äpfel und Birnen" {
		t.Errorf("subject %q", one.Subject)
	}
	if !one.KnownFlags || !one.Seen || one.Flagged {
		t.Errorf("flags: known %v seen %v flagged %v", one.KnownFlags, one.Seen, one.Flagged)
	}
	if strings.Join(one.Tags, ",") != "To Do" {
		t.Errorf("tags %v, want [To Do]", one.Tags)
	}
	if !one.IsList() {
		t.Error("List-Unsubscribe not detected")
	}
	if one.Account != "alex%40example.com@imap.fastmail.com" || AccountAddress(one.Account) != "alex@example.com" {
		t.Errorf("account %q", one.Account)
	}

	two := byID(t, msgs, "Archive/2024")
	if two.Subject != "Folded subject" {
		t.Errorf("folded subject %q", two.Subject)
	}
	if !two.HasTime || two.Time.UTC().Format(time.RFC3339) != "2024-01-05T13:30:00Z" {
		t.Errorf("date %v %v", two.HasTime, two.Time)
	}
	if two.Seen || !two.Flagged {
		t.Error("message two should be unread and flagged")
	}
	if all := byID(t, msgs, "[Gmail]/All Mail"); all.HasTime {
		t.Error("unparseable date should give no time")
	}
}

func TestSearch(t *testing.T) {
	msgs, err := fixture(t).Load()
	if err != nil {
		t.Fatal(err)
	}
	count := func(f Filter) int { return len(Search(msgs, f, 0)) }
	cases := []struct {
		name string
		f    Filter
		want int
	}{
		{"all", Filter{}, 3},
		{"query in subject", Filter{Query: "äpfel"}, 1},
		{"query misses body without --body", Filter{Query: "needle"}, 0},
		{"query in body", Filter{Query: "needle", Body: true}, 1},
		{"html body as text", Filter{Query: "grüße", Body: true}, 1},
		{"account by address", Filter{Account: "alex@gmail.com"}, 1},
		{"mailbox", Filter{Mailbox: "archive"}, 1},
		{"tag any case", Filter{Tag: "to do"}, 1},
		{"unread", Filter{Unread: true}, 2},
		{"flagged", Filter{Flagged: true}, 2},
		{"list", Filter{List: true}, 1},
		{"from", Filter{From: "friend@"}, 2},
		{"since drops undated", Filter{Since: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)}, 2},
		{"before is exclusive", Filter{Before: time.Date(2024, 1, 5, 13, 30, 0, 0, time.UTC)}, 0},
	}
	for _, c := range cases {
		if got := count(c.f); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
	res := Search(msgs, Filter{}, 0)
	if res[0].Mailbox != "INBOX" || res[2].HasTime {
		t.Error("want newest first, undated last")
	}
	if len(Search(msgs, Filter{}, 1)) != 1 {
		t.Error("limit ignored")
	}
}

func TestFindPrefersCopyOutsideAllMail(t *testing.T) {
	msgs, _ := fixture(t).Load()
	copies := Find(msgs, NormalizeMessageID("message://%3Ctwo@example.com%3E"))
	if len(copies) != 2 || copies[0].Mailbox != "Archive/2024" {
		t.Fatalf("copies %v", copies)
	}
}

func TestReadBody(t *testing.T) {
	msgs, _ := fixture(t).Load()
	b, err := ReadBody(byID(t, msgs, "Archive/2024").Path, false)
	if err != nil {
		t.Fatal(err)
	}
	if b.Format != "html-as-text" || b.Text != "Grüße\n\nsecond" {
		t.Errorf("got %q (%s)", b.Text, b.Format)
	}
	b, _ = ReadBody(byID(t, msgs, "Archive/2024").Path, true)
	if b.Format != "html" || !strings.Contains(b.Text, "<p>") {
		t.Errorf("prefer HTML: got %s", b.Format)
	}
}

func TestStatsAndMailboxes(t *testing.T) {
	s := fixture(t)
	msgs, _ := s.Load()
	groups, total, err := Stats(msgs, "sender", "messages")
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || groups[0].Key != "friend@people.example" || groups[0].Messages != 1 {
		t.Errorf("stats dedupe: total %d, groups %+v", total, groups)
	}
	if _, _, err := Stats(msgs, "nope", "messages"); err == nil {
		t.Error("unknown grouping accepted")
	}
	names, err := s.MailboxNames()
	if err != nil {
		t.Fatal(err)
	}
	mbs := Mailboxes(msgs, names)
	if len(mbs) != 5 {
		t.Fatalf("got %d mailboxes, want 5 including the empty ones", len(mbs))
	}
	for _, mb := range mbs {
		if mb.Mailbox == "Empty" && mb.Messages != 0 {
			t.Error("empty mailbox has messages")
		}
	}
}

func TestParseDate(t *testing.T) {
	cases := map[string]string{
		"Tue, 3 Nov 2026 10:00:00 +0100":       "2026-11-03T09:00:00Z",
		"Tue,3 Nov 2026 10:00:00 +0100":        "2026-11-03T09:00:00Z",
		"3 Nov 2026 10:00 GMT":                 "2026-11-03T10:00:00Z",
		"Wed, 01 Jan 99 23:59:59 PST":          "1999-01-02T07:59:59Z",
		"Nov 3 2026 10:00:00 -0000":            "2026-11-03T10:00:00Z",
		"Tue, 3 Nov 2026 10.00.00 +0000":       "2026-11-03T10:00:00Z",
		"Tue, 3 Nov 2026 10:00:00+0200":        "2026-11-03T08:00:00Z",
		"Mon, 3 Nov 2026 10:00:00 +0000 (UTC)": "2026-11-03T10:00:00Z",
	}
	for in, want := range cases {
		got, ok := ParseDate(in)
		if !ok || got.UTC().Format(time.RFC3339) != want {
			t.Errorf("ParseDate(%q) = %v %v, want %s", in, got.UTC(), ok, want)
		}
	}
	for _, bad := range []string{"", "garbage", "32 Nov 2026 10:00:00 +0000", "3 Foo 2026 10:00 +0000"} {
		if _, ok := ParseDate(bad); ok {
			t.Errorf("ParseDate(%q) accepted", bad)
		}
	}
}

func TestParseBound(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.Local)
	if got, _ := ParseBound("2y", now); got.Year() != 2024 {
		t.Errorf("2y: %v", got)
	}
	if got, _ := ParseBound("30d", now); !got.Equal(now.AddDate(0, 0, -30)) {
		t.Errorf("30d: %v", got)
	}
	if got, _ := ParseBound("2026-10-01", now); got.Day() != 1 || got.Location() != time.Local {
		t.Errorf("iso: %v", got)
	}
	if _, err := ParseBound("yesterday", now); err == nil {
		t.Error("accepted bad date")
	}
}

func TestMessageURLs(t *testing.T) {
	url := MessageIDToURL("<a/b+c d@host.example>")
	if url != "message://%3Ca%2Fb%2Bc%20d@host.example%3E" {
		t.Errorf("url %s", url)
	}
	for _, in := range []string{url, "<a/b+c d@host.example>", "a/b+c d@host.example"} {
		if got := NormalizeMessageID(in); got != "<a/b+c d@host.example>" {
			t.Errorf("NormalizeMessageID(%q) = %q", in, got)
		}
	}
	if !AccountMatches("ALEX@example.com", "alex%40example.com@imap.fastmail.com") || AccountMatches("gmail", "alex%40example.com@imap.fastmail.com") {
		t.Error("AccountMatches")
	}
}

func TestSender(t *testing.T) {
	cases := map[string][2]string{
		`"Shop" <News@Shop.example>`:   {"news@shop.example", "Shop"},
		"plain@x.example":              {"plain@x.example", ""},
		`Broken "name <bad@x.example>`: {"bad@x.example", "Broken \"name"},
	}
	for in, want := range cases {
		if a, n := Sender(in); a != want[0] || n != want[1] {
			t.Errorf("Sender(%q) = %q, %q", in, a, n)
		}
	}
}

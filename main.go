// Command mailmate-cli searches and reads MailMate's local message store.
// It never changes mail: no command writes to MailMate's folders.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mateuszalmannai/mailmate-cli/internal/store"
)

const usage = `mailmate-cli searches and reads MailMate's local message store. It never changes mail.

Usage:
  mailmate-cli search [query] [filters] [--body] [--limit N]
  mailmate-cli show <message://URL | Message-ID> [--html] [--no-body] [--max-chars N]
  mailmate-cli stats --by sender|domain|list|mailbox|account|year|month|tag [filters] [--top N] [--sort KEY]
  mailmate-cli mailboxes [--account S]
  mailmate-cli tags
  mailmate-cli version

Filters (search and stats):
  --from S       From header contains S
  --account S    account name or email address contains S
  --mailbox S    mailbox name contains S
  --tag NAME     has this MailMate tag
  --since D      dated on or after D (ISO date like 2026-10-01, or age: 30d, 8w, 6m, 2y)
  --before D     dated before D
  --unread       unread in MailMate
  --flagged      flagged in MailMate
  --list         mailing-list mail (has List-Id or List-Unsubscribe)

Output is JSON. --pretty indents it. MAILMATE_DIR overrides the MailMate data
folder (default ~/Library/Application Support/MailMate).
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		var u usageError
		if errors.As(err, &u) {
			fmt.Fprintf(os.Stderr, "mailmate-cli: %v\n\n%s", err, usage)
			os.Exit(2)
		}
		fmt.Fprintf(os.Stderr, "mailmate-cli: %v\n", err)
		os.Exit(1)
	}
}

type usageError struct{ error }

func usagef(format string, a ...any) error { return usageError{fmt.Errorf(format, a...)} }

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return usagef("no command given")
	}
	cmd, args := args[0], args[1:]
	switch cmd {
	case "-h", "--help", "help":
		fmt.Fprint(out, usage)
		return nil
	case "version", "--version":
		fmt.Fprintln(out, version())
		return nil
	case "search", "show", "stats", "mailboxes", "tags":
	default:
		return usagef("unknown command %q", cmd)
	}

	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	pretty := fs.Bool("pretty", false, "")
	var f store.Filter
	var since, before string
	if cmd == "search" || cmd == "stats" || cmd == "mailboxes" {
		fs.StringVar(&f.Account, "account", "", "")
	}
	if cmd == "search" || cmd == "stats" {
		fs.StringVar(&f.From, "from", "", "")
		fs.StringVar(&f.Mailbox, "mailbox", "", "")
		fs.StringVar(&f.Tag, "tag", "", "")
		fs.StringVar(&since, "since", "", "")
		fs.StringVar(&before, "before", "", "")
		fs.BoolVar(&f.Unread, "unread", false, "")
		fs.BoolVar(&f.Flagged, "flagged", false, "")
		fs.BoolVar(&f.List, "list", false, "")
	}
	limit := fs.Int("limit", 20, "")
	body := fs.Bool("body", false, "")
	html := fs.Bool("html", false, "")
	noBody := fs.Bool("no-body", false, "")
	maxChars := fs.Int("max-chars", 20000, "")
	by := fs.String("by", "", "")
	top := fs.Int("top", 25, "")
	sortBy := fs.String("sort", "messages", "")

	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return usageError{err}
	}
	now := time.Now()
	if since != "" {
		if f.Since, err = store.ParseBound(since, now); err != nil {
			return usageError{err}
		}
	}
	if before != "" {
		if f.Before, err = store.ParseBound(before, now); err != nil {
			return usageError{err}
		}
	}

	s, err := store.Open(store.DefaultRoot())
	if err != nil {
		return fmt.Errorf("cannot read MailMate's messages (%v); is MailMate set up, or is MAILMATE_DIR wrong?", err)
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	if *pretty {
		enc.SetIndent("", "  ")
	}

	if cmd == "tags" {
		tags, err := s.Tags()
		if err != nil {
			return err
		}
		return enc.Encode(nonNil(tags))
	}

	msgs, err := s.Load()
	if err != nil {
		return err
	}

	switch cmd {
	case "search":
		f.Query = strings.Join(pos, " ")
		f.Body = *body
		if f.Body && f.Query == "" {
			return usagef("--body needs a query")
		}
		var res []searchResult
		for _, m := range store.Search(msgs, f, *limit) {
			res = append(res, summary(m))
		}
		return enc.Encode(nonNil(res))

	case "show":
		if len(pos) != 1 {
			return usagef("show takes one message:// URL or Message-ID")
		}
		copies := store.Find(msgs, store.NormalizeMessageID(pos[0]))
		if len(copies) == 0 {
			return fmt.Errorf("no message with Message-ID %s; MailMate may not have downloaded it", store.NormalizeMessageID(pos[0]))
		}
		m := copies[0]
		r := showResult{searchResult: summary(m)}
		for _, c := range copies[1:] {
			r.AlsoIn = append(r.AlsoIn, c.Mailbox)
		}
		if !*noBody {
			b, err := store.ReadBody(m.Path, *html)
			if err != nil {
				return err
			}
			r.Body, r.BodyFormat = b.Text, b.Format
			if *maxChars > 0 && utf8.RuneCountInString(r.Body) > *maxChars {
				r.Body = string([]rune(r.Body)[:*maxChars])
				r.BodyTruncated = true
			}
		}
		return enc.Encode(r)

	case "stats":
		if *by == "" {
			return usagef("stats needs --by: %s", strings.Join(store.GroupBy, ", "))
		}
		groups, total, err := store.Stats(store.Select(msgs, f), *by, *sortBy)
		if err != nil {
			return usageError{err}
		}
		shown := groups
		if *top > 0 && len(shown) > *top {
			shown = shown[:*top]
		}
		return enc.Encode(map[string]any{
			"messages": total,
			"groups":   len(groups),
			"by":       *by,
			"top":      nonNil(shown),
		})

	case "mailboxes":
		names, err := s.MailboxNames()
		if err != nil {
			return err
		}
		var mine []*store.Message
		var mineNames [][2]string
		for _, m := range msgs {
			if f.Account == "" || store.AccountMatches(f.Account, m.Account) {
				mine = append(mine, m)
			}
		}
		for _, n := range names {
			if f.Account == "" || store.AccountMatches(f.Account, n[0]) {
				mineNames = append(mineNames, n)
			}
		}
		return enc.Encode(nonNil(store.Mailboxes(mine, mineNames)))
	}
	return nil
}

// parseInterleaved parses flags that come before, between or after
// positional arguments, and returns the positional arguments.
func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

type searchResult struct {
	MessageURL      string   `json:"message_url"`
	MessageID       string   `json:"message_id"`
	Subject         string   `json:"subject"`
	From            string   `json:"from"`
	To              string   `json:"to,omitempty"`
	Cc              string   `json:"cc,omitempty"`
	Date            string   `json:"date"`
	Account         string   `json:"account"`
	Mailbox         string   `json:"mailbox"`
	Tags            []string `json:"tags"`
	Unread          *bool    `json:"unread"` // null when MailMate has no flags for it
	Flagged         bool     `json:"flagged,omitempty"`
	Answered        bool     `json:"answered,omitempty"`
	ListID          string   `json:"list_id,omitempty"`
	ListUnsubscribe bool     `json:"list_unsubscribe,omitempty"`
	Bytes           int64    `json:"bytes"`
}

type showResult struct {
	searchResult
	AlsoIn        []string `json:"also_in,omitempty"`
	Body          string   `json:"body,omitempty"`
	BodyFormat    string   `json:"body_format,omitempty"`
	BodyTruncated bool     `json:"body_truncated,omitempty"`
}

func summary(m *store.Message) searchResult {
	r := searchResult{
		MessageURL:      m.URL(),
		MessageID:       m.MessageID,
		Subject:         m.Subject,
		From:            m.From,
		To:              m.To,
		Cc:              m.Cc,
		Date:            m.DateRaw,
		Account:         store.AccountAddress(m.Account),
		Mailbox:         m.Mailbox,
		Tags:            nonNil(m.Tags),
		Flagged:         m.Flagged,
		Answered:        m.Answered,
		ListID:          m.ListID,
		ListUnsubscribe: m.ListUnsubscribe,
		Bytes:           m.Size,
	}
	if m.HasTime {
		r.Date = m.Time.Local().Format(time.RFC3339)
	}
	if m.KnownFlags {
		unread := !m.Seen
		r.Unread = &unread
	}
	return r
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

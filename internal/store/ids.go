package store

import (
	"fmt"
	"net/url"
	"strings"
)

// MessageIDToURL converts a Message-ID to MailMate's message:// URL:
// message://%3C<id>%3E, percent-encoded except letters, digits, "_.-~" and
// "@" (MailMate's "Copy as Link" leaves "@" unencoded).
func MessageIDToURL(id string) string {
	id = strings.TrimSpace(id)
	if strings.HasPrefix(id, "<") && strings.HasSuffix(id, ">") {
		id = id[1 : len(id)-1]
	}
	var b strings.Builder
	b.WriteString("message://%3C")
	for i := 0; i < len(id); i++ {
		c := id[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_.-~@", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	b.WriteString("%3E")
	return b.String()
}

// NormalizeMessageID turns a message:// URL or a Message-ID with or without
// angle brackets into a Message-ID with angle brackets.
func NormalizeMessageID(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "message:") {
		s = strings.TrimPrefix(strings.TrimPrefix(s, "message:"), "//")
		s = lenientUnescape(s)
	}
	if !strings.HasPrefix(s, "<") {
		s = "<" + s
	}
	if !strings.HasSuffix(s, ">") {
		s += ">"
	}
	return s
}

// lenientUnescape decodes %XX sequences and leaves invalid ones as they are.
func lenientUnescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			b.WriteByte(unhex(s[i+1])<<4 | unhex(s[i+2]))
			i += 2
			continue
		}
		b.WriteByte(s[i])
	}
	return strings.ToValidUTF8(b.String(), "�")
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}

// AccountAddress derives the email address from an account directory name.
// MailMate names account directories <login>@<imap-host>, with an "@" in the
// login percent-encoded: "name%40fastmail.com@imap.fastmail.com" gives
// "name@fastmail.com", "name@imap.gmail.com" gives "name@gmail.com".
func AccountAddress(account string) string {
	decoded, err := url.PathUnescape(account)
	if err != nil {
		decoded = account
	}
	i := strings.LastIndex(decoded, "@")
	if i < 0 {
		return decoded
	}
	login, host := decoded[:i], decoded[i+1:]
	if strings.Contains(login, "@") {
		return login
	}
	return login + "@" + strings.TrimPrefix(host, "imap.")
}

// AccountMatches reports whether filter is a case-insensitive substring of
// the account directory name, its decoded form, or its email address.
func AccountMatches(filter, account string) bool {
	needle := strings.ToLower(filter)
	decoded, err := url.PathUnescape(account)
	if err != nil {
		decoded = account
	}
	for _, s := range []string{account, decoded, AccountAddress(account)} {
		if strings.Contains(strings.ToLower(s), needle) {
			return true
		}
	}
	return false
}

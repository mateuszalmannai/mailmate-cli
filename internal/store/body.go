package store

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // decode non-UTF-8 parts
	"golang.org/x/net/html"
)

const maxPartBytes = 10 << 20

// Body holds the text of a message.
type Body struct {
	Text   string
	Format string // "text", "html", or "html-as-text"
}

// ReadBody returns the first non-empty text/plain part, else the first
// text/html part converted to plain text. With preferHTML, the HTML part is
// returned as HTML when there is one. A message whose MIME structure cannot be
// parsed returns the raw text after its headers.
func ReadBody(path string, preferHTML bool) (Body, error) {
	f, err := os.Open(path)
	if err != nil {
		return Body{}, err
	}
	defer f.Close()
	plain, htmlText, ok := readParts(f)
	if !ok {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return Body{}, err
		}
		return Body{Text: rawBody(f), Format: "text"}, nil
	}
	switch {
	case preferHTML && htmlText != "":
		return Body{Text: htmlText, Format: "html"}, nil
	case plain != "":
		return Body{Text: plain, Format: "text"}, nil
	case htmlText != "":
		return Body{Text: HTMLToText(htmlText), Format: "html-as-text"}, nil
	}
	return Body{Format: "text"}, nil
}

// readParts walks the MIME tree and returns the first non-empty text/plain
// and text/html parts. ok is false when the message cannot be parsed.
func readParts(r io.Reader) (plain, htmlText string, ok bool) {
	e, err := message.Read(bufio.NewReader(r))
	if e == nil {
		return "", "", false
	}
	_ = err // unknown charsets and encodings still give a usable entity
	walkErr := e.Walk(func(_ []int, part *message.Entity, err error) error {
		if err != nil || part == nil {
			return nil
		}
		t, _, _ := part.Header.ContentType()
		t = strings.ToLower(t)
		if t == "" {
			t = "text/plain"
		}
		if strings.HasPrefix(t, "multipart/") {
			return nil
		}
		if (t == "text/plain" && plain == "") || (t == "text/html" && htmlText == "") {
			b, _ := io.ReadAll(io.LimitReader(part.Body, maxPartBytes))
			s := toUTF8(b)
			if strings.TrimSpace(s) == "" {
				return nil
			}
			if t == "text/plain" {
				plain = s
			} else {
				htmlText = s
			}
		}
		return nil
	})
	return plain, htmlText, walkErr == nil || plain != "" || htmlText != ""
}

func rawBody(r io.Reader) string {
	data, _ := io.ReadAll(io.LimitReader(r, maxPartBytes))
	for _, sep := range []string{"\r\n\r\n", "\n\n"} {
		if i := bytes.Index(data, []byte(sep)); i >= 0 {
			return toUTF8(data[i+len(sep):])
		}
	}
	return ""
}

// bodyContains reports whether the message text contains query (any case).
func bodyContains(path, query string) bool {
	b, err := ReadBody(path, false)
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(b.Text), strings.ToLower(query))
}

var (
	blockTags  = map[string]bool{"p": true, "div": true, "br": true, "li": true, "tr": true, "table": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "blockquote": true, "hr": true, "section": true, "article": true}
	skipTags   = map[string]bool{"script": true, "style": true, "head": true, "title": true}
	spaces     = regexp.MustCompile(`[ \t\x{00a0}]+`)
	blankLines = regexp.MustCompile(`\n\s*\n\s*\n+`)
)

// HTMLToText extracts readable text from HTML: no scripts or styles, a line
// break for each block element, runs of whitespace collapsed.
func HTMLToText(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	skip := 0
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			out := spaces.ReplaceAllString(b.String(), " ")
			lines := strings.Split(out, "\n")
			for i, l := range lines {
				lines[i] = strings.TrimSpace(l)
			}
			return strings.TrimSpace(blankLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			if skipTags[string(name)] {
				if tt == html.StartTagToken {
					skip++
				}
			} else if blockTags[string(name)] {
				b.WriteByte('\n')
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if skipTags[string(name)] && skip > 0 {
				skip--
			} else if blockTags[string(name)] {
				b.WriteByte('\n')
			}
		case html.TextToken:
			if skip == 0 {
				b.WriteString(strings.ReplaceAll(string(z.Text()), "\n", " "))
			}
		}
	}
}

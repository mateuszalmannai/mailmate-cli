package store

import (
	"bufio"
	"bytes"
	"io"
	"mime"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/emersion/go-message/charset"
	"golang.org/x/text/encoding/charmap"
)

// maxHeaderBytes caps how much of a file is read when looking for the end of
// the header block, so a file without one cannot be read whole.
const maxHeaderBytes = 256 << 10

var wanted = map[string]bool{
	"message-id": true, "subject": true, "from": true, "to": true, "cc": true,
	"date": true, "keywords": true, "list-id": true, "list-unsubscribe": true,
}

// readHeaders reads only the header block of an .eml file and returns the
// headers the index needs, keyed by lowercase name. Folded lines are joined
// with a space. A repeated header keeps its last value.
func readHeaders(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseHeaderBlock(io.LimitReader(f, maxHeaderBytes))
}

func parseHeaderBlock(r io.Reader) (map[string]string, error) {
	raw := map[string]string{}
	current := ""
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimRight(line, "\r\n")
			if len(trimmed) == 0 {
				break // blank line ends the headers
			}
			if line[0] == ' ' || line[0] == '\t' {
				if _, ok := raw[current]; ok {
					raw[current] += " " + toUTF8(bytes.TrimSpace(line))
				}
			} else if i := bytes.IndexByte(line, ':'); i >= 0 {
				current = strings.ToLower(strings.TrimSpace(string(line[:i])))
				if wanted[current] {
					raw[current] = toUTF8(bytes.TrimSpace(line[i+1:]))
				} else {
					current = ""
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return raw, err
		}
	}
	return raw, nil
}

// toUTF8 returns b as a string. Raw 8-bit headers that are not valid UTF-8
// are usually Latin-1 or Windows-1252, so they are decoded as Windows-1252.
func toUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	s, err := charmap.Windows1252.NewDecoder().Bytes(b)
	if err != nil {
		return strings.ToValidUTF8(string(b), "�")
	}
	return string(s)
}

var wordDecoder = &mime.WordDecoder{CharsetReader: charset.Reader}

// decodeHeader decodes RFC 2047 encoded words (=?UTF-8?B?...?=) and trims
// surrounding space, which a value folded onto its second line starts with.
// A value that fails to decode is returned undecoded.
func decodeHeader(v string) string {
	v = strings.TrimSpace(v)
	if !strings.Contains(v, "=?") {
		return v
	}
	d, err := wordDecoder.DecodeHeader(v)
	if err != nil {
		return v
	}
	return strings.TrimSpace(d)
}

// parseKeywords splits an RFC 2822 Keywords header.
func parseKeywords(h string) []string {
	var out []string
	for _, k := range strings.Split(h, ",") {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}

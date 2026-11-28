package store

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"howett.net/plist"
)

// readCache parses a MailMate Database.noindex/Headers/<name>.cache and
// <name>.offsets pair. Each .offsets record is three little-endian uint32s
// (internal id, start, inclusive end) into .cache, a newline-separated string
// store in which many ids can share one string. It returns id → value; a
// missing database gives an empty map.
func readCache(dir, name string) (map[uint32]string, error) {
	data, err := os.ReadFile(filepath.Join(dir, name+".cache"))
	if errors.Is(err, fs.ErrNotExist) {
		return map[uint32]string{}, nil
	} else if err != nil {
		return nil, err
	}
	offsets, err := os.ReadFile(filepath.Join(dir, name+".offsets"))
	if errors.Is(err, fs.ErrNotExist) {
		return map[uint32]string{}, nil
	} else if err != nil {
		return nil, err
	}
	out := make(map[uint32]string, len(offsets)/12)
	for i := 0; i+12 <= len(offsets); i += 12 {
		id := binary.LittleEndian.Uint32(offsets[i:])
		start := int(binary.LittleEndian.Uint32(offsets[i+4:]))
		end := int(binary.LittleEndian.Uint32(offsets[i+8:])) + 1
		if start > end || end > len(data) {
			continue
		}
		out[id] = toUTF8(bytes.TrimRight(data[start:end], "\n"))
	}
	return out, nil
}

// readFlags maps each Message-ID to the IMAP flags MailMate has for it
// (\Seen, \Flagged, user keywords). When several internal ids share a
// Message-ID, their flags are merged.
func (s *Store) readFlags() (map[string][]string, error) {
	flags, err := readCache(s.headersDB(), "#flags")
	if err != nil {
		return nil, err
	}
	ids, err := readCache(s.headersDB(), "message-id")
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(flags))
	for id, f := range flags {
		mid := strings.TrimSpace(ids[id])
		if mid == "" {
			continue
		}
		out[mid] = append(out[mid], strings.Fields(f)...)
	}
	return out, nil
}

// Tag is a tag defined in MailMate's Preferences → Tags.
type Tag struct {
	Name    string `json:"name"`
	Keyword string `json:"keyword"` // IMAP keyword: serverKeyword, or the name when unset
}

// Tags reads Tags.plist. A missing file gives no tags.
func (s *Store) Tags() ([]Tag, error) {
	data, err := os.ReadFile(s.tagsPlist())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var doc struct {
		Tags []struct {
			DisplayName   string `plist:"displayName"`
			ServerKeyword string `plist:"serverKeyword"`
		} `plist:"tags"`
	}
	if _, err := plist.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	var out []Tag
	for _, t := range doc.Tags {
		kw := t.ServerKeyword
		if kw == "" {
			kw = t.DisplayName
		}
		if t.DisplayName != "" {
			out = append(out, Tag{Name: t.DisplayName, Keyword: kw})
		}
	}
	return out, nil
}

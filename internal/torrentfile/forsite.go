package torrentfile

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"time"
)

// rawDict splits a bencoded dictionary into its keys and their still
// encoded values.
func rawDict(b []byte) (map[string][]byte, error) {
	if len(b) < 2 || b[0] != 'd' {
		return nil, ErrInvalid
	}
	out := map[string][]byte{}
	i := 1
	for i < len(b) && b[i] != 'e' {
		key, next, err := readString(b, i)
		if err != nil {
			return nil, err
		}
		end, err := skip(b, next, 1)
		if err != nil {
			return nil, err
		}
		out[string(key)] = b[next:end]
		i = end
	}
	if i >= len(b) {
		return nil, ErrInvalid
	}
	return out, nil
}

// encodeDict writes a dictionary of encoded values, keys sorted as bencode
// requires.
func encodeDict(raw map[string][]byte) []byte {
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out bytes.Buffer
	out.WriteByte('d')
	for _, k := range keys {
		out.Write(encodeString(k))
		out.Write(raw[k])
	}
	out.WriteByte('e')
	return out.Bytes()
}

// ForSite makes a .torrent to upload to another site from the same files:
// the info dictionary keeps every file and piece hash, so nothing needs
// hashing again, but is marked private and gets source set, which gives it
// an info hash of its own; one client can't hold two torrents with the same
// hash, and private sites must not share swarms. Nothing of the old site
// comes along: no announce URLs (they hold the passkey), comment or other
// top-level keys. The site writes its own announce URL into the copy it
// hands back. Hybrid torrents keep their piece layers.
func (f *File) ForSite(source, createdBy string, now time.Time) ([]byte, error) {
	info, err := rawDict(f.raw["info"])
	if err != nil {
		return nil, fmt.Errorf("%w: the info dictionary", err)
	}
	if source == "" {
		return nil, fmt.Errorf("a source is needed for a new info hash")
	}
	info["source"] = encodeString(source)
	info["private"] = []byte("i1e")
	top := map[string][]byte{
		"info":          encodeDict(info),
		"creation date": []byte("i" + strconv.FormatInt(now.Unix(), 10) + "e"),
	}
	if createdBy != "" {
		top["created by"] = encodeString(createdBy)
	}
	if layers, ok := f.raw["piece layers"]; ok {
		top["piece layers"] = layers
	}
	return encodeDict(top), nil
}

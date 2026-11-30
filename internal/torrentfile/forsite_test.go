package torrentfile

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestForSite(t *testing.T) {
	// A multi-file torrent from another site: passkey in the announce URL,
	// that site's source, and a comment.
	orig := []byte("d8:announce45:https://other.example/announce?passkey=SECRET" +
		"13:announce-listll45:https://other.example/announce?passkey=SECRETee" +
		"7:comment13:from other.ex" +
		"4:infod5:filesld6:lengthi5e4:pathl5:a.mkveed6:lengthi3e4:pathl5:a.nfoeee" +
		"4:name4:Show12:piece lengthi16384e6:pieces20:ABCDEFGHIJKLMNOPQRST7:privatei1e6:source5:OTHERee")
	f, err := Parse(orig)
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.ForSite("NBy", "Stim", time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("SECRET")) || bytes.Contains(out, []byte("announce")) || bytes.Contains(out, []byte("comment")) {
		t.Errorf("something of the old site came along: %s", out)
	}
	nf, err := Parse(out)
	if err != nil {
		t.Fatalf("not a torrent: %v\n%s", err, out)
	}
	if nf.InfoHashes()[0] == f.InfoHashes()[0] {
		t.Error("same info hash as the original")
	}
	layout, err := nf.Layout()
	if err != nil || layout.Name != "Show" || len(layout.Files) != 2 || layout.Total() != 8 {
		t.Errorf("layout %+v, %v", layout, err)
	}
	info := string(nf.raw["info"])
	for _, want := range []string{"6:source3:NBy", "7:privatei1e", "6:pieces20:ABCDEFGHIJKLMNOPQRST", "12:piece lengthi16384e"} {
		if !strings.Contains(info, want) {
			t.Errorf("info lacks %q: %s", want, info)
		}
	}
	if !strings.Contains(string(out), "10:created by4:Stim") || !strings.Contains(string(out), "13:creation datei1700000000e") {
		t.Errorf("top level: %s", out)
	}
	// Made again, the same hash: the source decides it, not the time.
	again, _ := f.ForSite("NBy", "Stim", time.Now())
	ag, _ := Parse(again)
	if ag.InfoHashes()[0] != nf.InfoHashes()[0] {
		t.Error("the info hash depends on when it was made")
	}
}

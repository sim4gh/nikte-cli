package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestShareCode(t *testing.T) {
	for in, want := range map[string]string{
		"ab": "ab", " aB ": "aB", "nikte.co/ab": "ab", "https://nikte.co/s/ab/": "ab",
		"https://share.nikte.co/ab?x=1#y": "ab", "/": "", "": "",
	} {
		if got := shareCode(in); got != want {
			t.Errorf("shareCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrintShareActivity(t *testing.T) {
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })

	var a shareActivity
	// Same shape as GET /shares/{id}/activity, nulls included.
	err := json.Unmarshal([]byte(`{"shareId":"ab","summary":{"opens":2,"unlocks":1,"wrongPasswords":3,"plays":1,"finished":0,"downloads":1,"viewedNotDownloaded":1},
	 "visits":[
	  {"openedAt":"2026-12-27T18:00:00.000Z","unlockedAt":null,"wrongPasswords":0,"playedAt":"2026-12-27T18:00:05.000Z","pct":89.6,"downloadedAt":null,"device":"mobile","lastAt":"2026-12-27T18:01:00.000Z"},
	  {"openedAt":null,"unlockedAt":null,"wrongPasswords":3,"playedAt":null,"pct":null,"downloadedAt":null,"device":null,"lastAt":"2026-12-26T18:00:00.000Z"}],
	 "truncated":true}`), &a)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printShareActivity(&out, a)
	for _, want := range []string{"Opened: 2", "Downloaded: 1", "Viewed, not downloaded: 1", "Wrong passwords: 3", "89%", "(90% or more): 0", "Phone", "Dec 27, 2026", "Dec 26, 2026", "reached its limit"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}

	if strings.Contains(out.String(), "latest 100") {
		t.Error("two visits are the whole list")
	}
	out.Reset()
	printShareActivity(&out, shareActivity{Visits: make([]shareVisit, recentVisits)})
	if !strings.Contains(out.String(), "latest 100 visits") {
		t.Error("a full page must say it is not the whole list")
	}

	out.Reset()
	printShareActivity(&out, shareActivity{})
	if !strings.Contains(out.String(), "Nobody has opened it yet.") {
		t.Errorf("empty activity printed %q", out.String())
	}
}

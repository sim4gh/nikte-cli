package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestPrintUsers(t *testing.T) {
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })

	var out bytes.Buffer
	printUsers(&out, []userAccount{
		{Email: "a@example.com", Status: "CONFIRMED", Enabled: true, HasAccess: true, CreatedAt: "2026-06-08T18:26:33.198Z"},
		{Email: "b@example.com", Status: "UNCONFIRMED", Enabled: true},
		{Email: "c@example.com", Status: "CONFIRMED", Enabled: false, HasAccess: true},
	})
	lines := map[string]string{}
	for _, l := range strings.Split(out.String(), "\n") {
		for _, who := range []string{"a@", "b@", "c@"} {
			if strings.Contains(l, who) {
				lines[who] = l
			}
		}
	}
	for who, want := range map[string][]string{
		"a@": {"Confirmed", "Yes", "Jun 8, 2026"},
		"b@": {"Not confirmed", "No"},
		"c@": {"Disabled", "No"},
	} {
		for _, w := range want {
			if !strings.Contains(lines[who], w) {
				t.Errorf("row %q must contain %q", lines[who], w)
			}
		}
	}
	if !strings.Contains(out.String(), "Total: 3 users") {
		t.Errorf("missing total in %q", out.String())
	}
}

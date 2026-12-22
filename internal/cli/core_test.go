package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sim4gh/nikte-cli/internal/api"
)

func TestLooksLikePath(t *testing.T) {
	for _, in := range []string{"reporte.pdf", "./x", "../x", "/tmp/x", "~/x", "mi archivo.mp4", "backup.7z", "a.tar.gz", "documentos/contrato", "src/main.c", "main.c", ".env"} {
		if !looksLikePath(in) {
			t.Errorf("%q should look like a path", in)
		}
	}
	for _, in := range []string{"hola", "Hello, World!", "Listo.", "v1.2", "https://nikte.co/a.pdf", "linea 1\nnota.txt"} {
		if looksLikePath(in) {
			t.Errorf("%q should be text", in)
		}
	}
}

func TestAddRejectsMistakesBeforeUploading(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no session: nothing here can reach the backend
	dir := t.TempDir()
	missing := filepath.Join(dir, "no-existe.pdf")
	for input, want := range map[string]string{dir: "is a folder", missing: "not found"} {
		if err := runAdd(nil, []string{input}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("runAdd(%q) = %v, want %q", input, err, want)
		}
	}
	for _, secret := range []string{"clave/privada", dir} {
		addEncrypt = true
		err := runAdd(nil, []string{secret})
		addEncrypt = false
		if err == nil || strings.Contains(err.Error(), filepath.Base(secret)) {
			t.Errorf("a secret must be rejected without being printed, got %v", err)
		}
	}
	notADir := filepath.Join(dir, "plano")
	if err := os.WriteFile(notADir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runAdd(nil, []string{filepath.Join(notADir, "x.pdf")}); err == nil || strings.Contains(err.Error(), "not found") {
		t.Errorf("the real read error must be reported, got %v", err)
	}
	if err := maxOneInput(nil, []string{"a.pdf", "b.pdf"}); err == nil {
		t.Error("two inputs should be rejected")
	}

	if err := runAdd(nil, []string{""}); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("empty input must not fall back to the clipboard, got %v", err)
	}

	addTTL = "2w"
	defer func() { addTTL = defaultTTL }()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runAdd(nil, []string{file}); err == nil || !strings.Contains(err.Error(), "--ttl") {
		t.Errorf("invalid ttl = %v", err)
	}
}

func TestAddShareLivesAsLongAsTheItem(t *testing.T) {
	defer func() { addPermanent, addTTL = false, defaultTTL }()
	for ttl, want := range map[string]int{"1h": 1, "24h": 1, "25h": 2, "7d": 7} {
		addTTL = ttl
		if got := addShareDays(); got != want {
			t.Errorf("ttl %s: %d days, want %d", ttl, got, want)
		}
	}
	addPermanent = true
	if got := addShareDays(); got != permanentShareDays {
		t.Errorf("permanent: %d days", got)
	}
}

func TestValidateShareExpires(t *testing.T) {
	for _, ok := range []string{"", "12h", "7d", "3650d"} {
		if err := validateShareExpires(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"2w", "0d", "-3d", "7", "abc"} {
		if validateShareExpires(bad) == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestFetchPages(t *testing.T) {
	reply := func(status int, body map[string]any) *api.Response {
		raw, _ := json.Marshal(body)
		return &api.Response{StatusCode: status, Body: raw}
	}
	short := func(id string) []map[string]any { return []map[string]any{{"shortId": id}} }
	var asked []string
	get := func(path string) (*api.Response, error) {
		asked = append(asked, path)
		switch path {
		case "/shorts":
			return reply(200, map[string]any{"shorts": short("a"), "nextToken": "x+/="}), nil
		case "/shorts?nextToken=x%2B%2F%3D":
			return reply(200, map[string]any{"shorts": short("b"), "nextToken": nil}), nil
		}
		return nil, errors.New("unexpected " + path)
	}

	items, more, err := fetchPages(get, "/shorts", true, parseShorts)
	if err != nil || more || len(items) != 2 || items[1].ID != "b" {
		t.Fatalf("everything: items=%v more=%v err=%v", items, more, err)
	}

	asked = nil
	items, more, err = fetchPages(get, "/shorts", false, parseShorts)
	if err != nil || !more || len(items) != 1 || !reflect.DeepEqual(asked, []string{"/shorts"}) {
		t.Fatalf("first page: items=%v more=%v err=%v asked=%v", items, more, err, asked)
	}

	fail := func(string) (*api.Response, error) { return reply(500, map[string]any{"message": "boom"}), nil }
	if _, _, err := fetchPages(fail, "/shorts", true, parseShorts); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("a failed page must be an error, got %v", err)
	}
}

func TestShortcutsRejectArguments(t *testing.T) {
	for _, name := range []string{"c", "sc"} {
		cmd, _, err := rootCmd.Find([]string{name})
		if err != nil {
			t.Fatal(err)
		}
		if cmd.Args == nil || cmd.Args(cmd, []string{"uno.pdf"}) == nil {
			t.Errorf("nk %s must reject arguments", name)
		}
	}
}

func TestFetchPagesStopsOnATokenCycle(t *testing.T) {
	next := map[string]string{"/shorts": "A", "/shorts?nextToken=A": "B", "/shorts?nextToken=B": "A"}
	get := func(path string) (*api.Response, error) {
		raw, _ := json.Marshal(map[string]any{"shorts": []any{}, "nextToken": next[path]})
		return &api.Response{StatusCode: 200, Body: raw}, nil
	}
	if _, _, err := fetchPages(get, "/shorts", true, parseShorts); err == nil {
		t.Error("a token cycle must end with an error")
	}
}

func TestCheckUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.bin")
	if err := os.WriteFile(path, []byte("uno"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	before, _ := file.Stat()
	if err := checkUnchanged(file, before); err != nil {
		t.Errorf("untouched file: %v", err)
	}
	if err := os.WriteFile(path, []byte("version dos"), 0o600); err != nil {
		t.Fatal(err)
	}
	if checkUnchanged(file, before) == nil {
		t.Error("a rewritten file must be rejected")
	}
}

func TestTUIKeepsTheCursorVisible(t *testing.T) {
	m := newTUIModel(make([]Item, 300))
	m.height = 24
	for _, cursor := range []int{0, 1, 150, 298, 299} {
		m.cursor = cursor
		start, end := m.visibleRange()
		if cursor < start || cursor >= end || end-start != 24-tuiChromeRows {
			t.Errorf("cursor %d outside %d-%d", cursor, start, end)
		}
		if lines := strings.Count(m.View(), "\n") + 1; lines > m.height {
			t.Errorf("cursor %d: view uses %d lines of %d", cursor, lines, m.height)
		}
	}
	m.items = m.items[:3]
	m.cursor = 2
	if start, end := m.visibleRange(); start != 0 || end != 3 {
		t.Errorf("short list: %d-%d", start, end)
	}
}

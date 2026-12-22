package i18n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var verb = regexp.MustCompile(`%[-+# 0]*[0-9.]*[a-zA-Z%]`)
var flagName = regexp.MustCompile(`--[a-z][a-z-]*`)

// sourceTexts returns the arguments of every i18n.T and i18n.L call in nk.
func sourceTexts(t *testing.T) (short map[string]bool, long [][2]string) {
	t.Helper()
	short = map[string]bool{}
	fset := token.NewFileSet()
	text := func(e ast.Expr) string {
		lit, ok := e.(*ast.BasicLit)
		if !ok {
			t.Fatalf("%s: i18n needs literal texts", fset.Position(e.Pos()))
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	err := filepath.WalkDir("..", func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "i18n" {
				return true
			}
			switch sel.Sel.Name {
			case "T":
				short[text(call.Args[0])] = true
			case "L":
				long = append(long, [2]string{text(call.Args[0]), text(call.Args[1])})
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return short, long
}

func TestCatalogMatchesTheSource(t *testing.T) {
	short, long := sourceTexts(t)
	if len(short) < 300 || len(long) < 10 {
		t.Fatalf("found only %d texts and %d long texts", len(short), len(long))
	}
	for en := range short {
		if spanish[en] == "" {
			t.Errorf("no Spanish text for %q", en)
		}
	}
	for en, es := range spanish {
		if !short[en] {
			t.Errorf("%q is not used", en)
		}
		if e, s := verb.FindAllString(en, -1), verb.FindAllString(es, -1); !slices.Equal(e, s) {
			t.Errorf("%q has verbs %v, its translation %v", en, e, s)
		}
		if ws := func(s string) string { return s[:len(s)-len(strings.TrimLeft(s, "\n"))] }; ws(en) != ws(es) {
			t.Errorf("%q and its translation start with different line breaks", en)
		}
		if strings.HasSuffix(en, "\n") != strings.HasSuffix(es, "\n") {
			t.Errorf("%q and its translation end differently", en)
		}
	}
	for _, l := range long {
		if e, s := flagName.FindAllString(l[0], -1), flagName.FindAllString(l[1], -1); !slices.Equal(e, s) {
			t.Errorf("help %.40q has flags %v, its translation %v", l[0], e, s)
		}
	}
}

func TestLanguagePriority(t *testing.T) {
	for _, tc := range []struct {
		name       string
		env        map[string]string
		terminal   bool
		configured string
		want       string
	}{
		{"nothing set", nil, true, "", "en"},
		{"computer in Spanish", map[string]string{"LANG": "es_MX.UTF-8"}, true, "", "es"},
		{"computer in English", map[string]string{"LANG": "en_US.UTF-8"}, true, "", "en"},
		{"another language", map[string]string{"LANG": "est"}, true, "", "en"},
		{"LC_ALL beats LANG", map[string]string{"LC_ALL": "en_US.UTF-8", "LANG": "es_MX.UTF-8"}, true, "", "en"},
		{"LC_MESSAGES beats LANG", map[string]string{"LC_MESSAGES": "es", "LANG": "en_US.UTF-8"}, true, "", "es"},
		{"configuration beats the computer", map[string]string{"LANG": "en_US.UTF-8"}, true, "es", "es"},
		{"invalid configuration is ignored", map[string]string{"LANG": "es_MX"}, true, "fr", "es"},
		{"scripts get English", map[string]string{"LANG": "es_MX.UTF-8"}, false, "es", "en"},
		{"NK_LANG beats everything", map[string]string{"NK_LANG": "es", "LANG": "en_US.UTF-8"}, false, "en", "es"},
		{"NK_LANG can ask for English", map[string]string{"NK_LANG": "en", "LANG": "es_MX.UTF-8"}, true, "es", "en"},
		{"invalid NK_LANG is ignored", map[string]string{"NK_LANG": "fr"}, true, "es", "es"},
	} {
		if got := resolve(func(k string) string { return tc.env[k] }, tc.terminal, tc.configured); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestConfigLangReadsTheFile(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA"} {
		t.Setenv(name, home)
	}
	if got := configLang(); got != "" {
		t.Errorf("without a file: %q", got)
	}
	for _, dir := range []string{"nikte", "Library/Application Support/nikte"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, dir, "config.json"), []byte(`{"lang":"es"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := configLang(); got != "es" {
		t.Errorf("got %q, want es", got)
	}
}

func TestDates(t *testing.T) {
	day := time.Date(2026, 6, 8, 15, 4, 0, 0, time.UTC)
	for _, tc := range [][2]string{
		{date(English, day), "Jun 8, 2026"},
		{date(Spanish, day), "8 jun 2026"},
		{shortDate(English, day), "Jun 08"},
		{shortDate(Spanish, day), "8 jun"},
		{dateTime(English, day), "Jun 8, 2026 3:04 PM"},
		{dateTime(Spanish, day), "8 jun 2026, 15:04"},
	} {
		if tc[0] != tc[1] {
			t.Errorf("got %q, want %q", tc[0], tc[1])
		}
	}
}

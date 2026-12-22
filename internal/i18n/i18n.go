// Package i18n picks the language of what nk prints. English is the source text
// and the key of the Spanish catalog.
package i18n

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/sim4gh/nikte-cli/internal/config"
	"golang.org/x/term"
)

const (
	English = "en"
	Spanish = "es"
)

// Lang returns the language of this run.
var Lang = sync.OnceValue(func() string {
	return resolve(os.Getenv, term.IsTerminal(int(os.Stdout.Fd())), configLang())
})

// resolve picks the language. Output that is not read on a terminal stays in
// English unless NK_LANG asks otherwise: scripts parse it.
func resolve(env func(string) string, terminal bool, configured string) string {
	if l := env("NK_LANG"); IsSupported(l) {
		return l
	}
	if !terminal {
		return English
	}
	if IsSupported(configured) {
		return configured
	}
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := env(name); v != "" {
			if v == "es" || strings.HasPrefix(v, "es_") || strings.HasPrefix(v, "es-") || strings.HasPrefix(v, "es.") {
				return Spanish
			}
			return English
		}
	}
	return English
}

// configLang reads the lang key straight from the file. Texts are resolved while
// packages initialize, and config.Load would pin the configuration that early.
func configLang() string {
	path, err := config.GetConfigPath()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var cfg struct {
		Lang string `json:"lang"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return ""
	}
	return cfg.Lang
}

// IsSupported reports whether lang is a language nk speaks.
func IsSupported(lang string) bool {
	return lang == English || lang == Spanish
}

// T returns the text in the current language. Texts without a translation are
// returned as they are.
func T(en string) string {
	if Lang() == Spanish {
		if es, ok := spanish[en]; ok {
			return es
		}
	}
	return en
}

// L picks between two versions of a long text that would be unwieldy as a key.
func L(en, es string) string {
	if Lang() == Spanish {
		return es
	}
	return en
}

var months = [...]string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}

// Date formats a day: "Jun 8, 2026" or "8 jun 2026".
func Date(t time.Time) string { return date(Lang(), t) }

// ShortDate formats a day without the year: "Jun 08" or "8 jun".
func ShortDate(t time.Time) string { return shortDate(Lang(), t) }

// DateTime formats a moment: "Jun 8, 2026 3:04 PM" or "8 jun 2026, 15:04".
func DateTime(t time.Time) string { return dateTime(Lang(), t) }

func date(lang string, t time.Time) string {
	if lang == Spanish {
		return fmt.Sprintf("%s %d", shortDate(lang, t), t.Year())
	}
	return t.Format("Jan 2, 2006")
}

func shortDate(lang string, t time.Time) string {
	if lang == Spanish {
		return fmt.Sprintf("%d %s", t.Day(), months[t.Month()-1])
	}
	return t.Format("Jan 02")
}

func dateTime(lang string, t time.Time) string {
	if lang == Spanish {
		return date(lang, t) + ", " + t.Format("15:04")
	}
	return t.Format("Jan 2, 2006 3:04 PM")
}

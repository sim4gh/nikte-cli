package cli

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/sim4gh/nikte-cli/internal/i18n"
	"github.com/spf13/cobra"
)

// TestMain runs the tests in English whatever the language of the computer:
// the texts are chosen before any test can set it.
func TestMain(m *testing.M) {
	if i18n.Lang() == i18n.English || os.Getenv("NK_TEST_HELP") != "" {
		os.Exit(m.Run())
	}
	cmd := exec.Command(os.Args[0], os.Args[1:]...)
	cmd.Env = append(os.Environ(), "NK_LANG=en")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		os.Exit(1)
	}
}

func TestIsYes(t *testing.T) {
	for _, yes := range []string{"y", "YES\n", "s", "Si", "sí\n", "SÍ"} {
		if !isYes(yes) {
			t.Errorf("%q must confirm", yes)
		}
	}
	for _, no := range []string{"", "\n", "n", "no", "sin", "yep"} {
		if isYes(no) {
			t.Errorf("%q must not confirm", no)
		}
	}
}

func TestSpanishUsageErrors(t *testing.T) {
	run := func(args ...string) error {
		root := &cobra.Command{Use: "nk", SilenceErrors: true, SilenceUsage: true}
		child := &cobra.Command{Use: "d", Args: cobra.ExactArgs(1), Run: func(*cobra.Command, []string) {}}
		child.Flags().IntP("max", "m", 0, "")
		root.AddCommand(child)
		root.SetArgs(args)
		return root.Execute()
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"borra"}, `no existe el comando "borra"`},
		{[]string{"dd"}, "¿Quiso decir alguno de estos?\n\td"},
		{[]string{"d", "---x"}, "la opción ---x está mal escrita"},
		{[]string{"d"}, "lleva 1 dato(s) y recibió 0"},
		{[]string{"d", "x", "--nada"}, "no existe la opción --nada"},
		{[]string{"d", "x", "-z"}, "no existe la opción -z"},
		{[]string{"d", "x", "--max"}, "falta el valor de la opción --max"},
		{[]string{"d", "x", "--max", "uno"}, `el valor "uno" no sirve para la opción --max`},
	} {
		if got := spanishUsageError(run(tc.args...)).Error(); !strings.Contains(got, tc.want) {
			t.Errorf("nk %v: got %q, want %q", tc.args, got, tc.want)
		}
	}
	if err := errors.New("something else"); spanishUsageError(err) != err {
		t.Error("other errors must pass unchanged")
	}
}

func TestSpanishFlags(t *testing.T) {
	in := "  -h, --help           help for ls\n  -l, --limit string   Máximo\n      --max int        Vistas (default 1)\n"
	want := "  -h, --help           ayuda de ls\n  -l, --limit texto    Máximo\n      --max núm        Vistas (si no lo indica: 1)\n"
	if got := spanishFlags(in); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// TestHelpLanguage runs this same binary, because the language is chosen while
// packages initialize. Its output is a pipe, like the one scripts read.
func TestHelpLanguage(t *testing.T) {
	if os.Getenv("NK_TEST_HELP") != "" {
		rootCmd.SetArgs(strings.Fields(os.Getenv("NK_TEST_HELP")))
		rootCmd.SetOut(os.Stdout)
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return
	}
	help := func(lang, args string) string {
		home := t.TempDir()
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelpLanguage$")
		cmd.Env = append(os.Environ(), "NK_TEST_HELP="+args, "NK_LANG="+lang, "LC_ALL=es_MX.UTF-8", "HOME="+home, "XDG_CONFIG_HOME="+home, "APPDATA="+home)
		out, err := cmd.Output() // only stdout: it is what scripts read
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	// The language must not change how the arguments are read.
	if en, es := help("", "--help ls"), help("es", "--help ls"); !strings.HasPrefix(en, "nikte CLI") || !strings.HasPrefix(es, "nikte CLI") {
		t.Errorf("nk --help ls must show the general help in both languages, got\n%s\n%s", en, es)
	}
	for _, args := range []string{"--help", "ls --help"} {
		if got := help("", args); !strings.Contains(got, "Usage:") || strings.Contains(got, "Uso:") {
			t.Errorf("a script must read English even on a computer in Spanish, got\n%s", got)
		}
		if got := help("es", args); !strings.Contains(got, "Uso:") || strings.Contains(got, "Usage:") || strings.Contains(got, "help for") {
			t.Errorf("NK_LANG=es must give Spanish, got\n%s", got)
		}
	}
}

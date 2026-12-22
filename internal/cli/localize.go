package cli

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/sim4gh/nikte-cli/internal/i18n"
	"github.com/spf13/cobra"
)

// spanishUsage is cobra's own usage template with its headings in Spanish.
const spanishUsage = `Uso:{{if .Runnable}}
  {{.UseLine | spanishUse}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} [comando]{{end}}{{if gt (len .Aliases) 0}}

También:
  {{.NameAndAliases}}{{end}}{{if .HasAvailableSubCommands}}

Comandos:{{range .Commands}}{{if .IsAvailableCommand}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

Opciones:
{{.LocalFlags.FlagUsages | spanishFlags | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}

Opciones generales:
{{.InheritedFlags.FlagUsages | spanishFlags | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableSubCommands}}

Use "{{.CommandPath}} [comando] --help" para ver más sobre un comando.{{end}}
`

// localizeHelp translates the parts of the help that cobra writes itself.
func localizeHelp() {
	if i18n.Lang() != i18n.Spanish {
		return
	}
	cobra.AddTemplateFunc("spanishFlags", spanishFlags)
	cobra.AddTemplateFunc("spanishUse", spanishUse)
	rootCmd.SetUsageTemplate(spanishUsage)
	rootCmd.SetVersionTemplate("{{.Name}} versión {{.Version}}\n")
}

var spanishUse = strings.NewReplacer("[flags]", "[opciones]", "[input]", "[entrada]", "<file>", "<archivo>",
	"[subcommand] [args...]", "[subcomando] [datos...]").Replace

var flagType = regexp.MustCompile(`(?m)^(\s+(?:-\w, )?\s*--[\w-]+) (string|int)\b`)

var helpFlag = regexp.MustCompile(`(?m)( --(?:help|version) +)(?:help|version) for `)

// spanishFlags translates what cobra and pflag write about each flag: the kind of
// value, in the same width so that columns stay aligned, the default, and the
// description of --help and --version. It works on the finished text because
// registering those flags ahead of cobra changes how it reads the arguments.
func spanishFlags(usages string) string {
	usages = flagType.ReplaceAllStringFunc(usages, func(m string) string {
		if strings.HasSuffix(m, " string") {
			return strings.TrimSuffix(m, "string") + "texto "
		}
		return strings.TrimSuffix(m, "int") + "núm"
	})
	usages = helpFlag.ReplaceAllStringFunc(usages, func(m string) string {
		return strings.NewReplacer("help for", "ayuda de", "version for", "versión de").Replace(m)
	})
	return strings.ReplaceAll(usages, " (default ", " (si no lo indica: ")
}

// usageErrors are the messages cobra and pflag write for a mistyped command.
var usageErrors = []struct {
	pattern *regexp.Regexp
	spanish string
}{
	{regexp.MustCompile(`(?s)^unknown command (".*") for "[^"]*"\s+Did you mean this\?\n(.*?)\s*$`), "no existe el comando %s. ¿Quiso decir alguno de estos?\n%s"},
	{regexp.MustCompile(`^unknown command (".*") for "[^"]*"`), "no existe el comando %s. Use nk --help para ver los comandos"},
	{regexp.MustCompile(`^accepts (\d+) arg\(s\), received (\d+)$`), "este comando lleva %s dato(s) y recibió %s. Agregue --help para ver cómo se usa"},
	{regexp.MustCompile(`^accepts at most (\d+) arg\(s\), received (\d+)$`), "este comando lleva máximo %s dato(s) y recibió %s. Agregue --help para ver cómo se usa"},
	{regexp.MustCompile(`^accepts between (\d+) and (\d+) arg\(s\), received (\d+)$`), "este comando lleva entre %s y %s datos y recibió %s. Agregue --help para ver cómo se usa"},
	{regexp.MustCompile(`^requires at least (\d+) arg\(s\), only received (\d+)$`), "este comando lleva al menos %s dato(s) y recibió %s. Agregue --help para ver cómo se usa"},
	{regexp.MustCompile(`^bad flag syntax: (.+)$`), "la opción %s está mal escrita"},
	{regexp.MustCompile(`^unknown flag: (.+)$`), "no existe la opción %s"},
	{regexp.MustCompile(`^unknown shorthand flag: '.+' in (.+)$`), "no existe la opción %s"},
	{regexp.MustCompile(`^flag needs an argument: (?:'.+' in )?(.+)$`), "falta el valor de la opción %s"},
	{regexp.MustCompile(`^invalid argument (".*") for "(?:-\w, )?(--[\w-]+)" flag: `), "el valor %s no sirve para la opción %s"},
}

func translateUsageError(err error) error {
	if i18n.Lang() != i18n.Spanish {
		return err
	}
	return spanishUsageError(err)
}

func spanishUsageError(err error) error {
	for _, e := range usageErrors {
		if m := e.pattern.FindStringSubmatch(err.Error()); m != nil {
			values := make([]any, len(m)-1)
			for i, v := range m[1:] {
				values[i] = v
			}
			return errors.New(fmt.Sprintf(e.spanish, values...))
		}
	}
	return err
}

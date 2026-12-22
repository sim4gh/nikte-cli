package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/sim4gh/nikte-cli/internal/i18n"
	"github.com/spf13/cobra"
)

// Version is set at build time
var Version = "0.10.0"

// rootCmd represents the base command
var rootCmd = &cobra.Command{
	Use:   "nk",
	Short: i18n.T("nikte CLI - Ephemeral content management"),
	Long: i18n.L(`nikte CLI - Ephemeral content management

A fast CLI tool for managing ephemeral content with automatic TTL-based deletion.
Upload text, files, and screenshots with optional sharing capabilities.`, `nikte CLI - Comparta archivos con un enlace

Suba archivos, textos y capturas desde la terminal y compártalos con un enlace.
Lo que sube se borra solo al vencer, a menos que lo guarde para siempre.`),
	SilenceUsage:  true,
	SilenceErrors: true,
}

// Execute runs the root command
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", translateUsageError(err))
		os.Exit(1)
	}
}

func init() {
	rootCmd.Version = Version

	// Add all subcommands
	addAuthCommands()
	addHealthCommand()
	addConfigCommand()
	addAddCommand()
	addGetCommand()
	addListCommand()
	addDeleteCommand()
	addUpdateCommand()
	addExtendCommand()
	addShareCommand()
	addRecCommand()
	addTrustYouCommand()
	addShortcutCommands()
	addWaCommands()
	addLinkCommands()
	addUsersCommand()

	localizeHelp()

	// Custom root help with tree structure and inline aliases
	defaultHelp := rootCmd.HelpFunc()
	rootCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if cmd == rootCmd {
			printRootHelp()
		} else {
			defaultHelp(cmd, args)
		}
	})
}

func printRootHelp() {
	fmt.Print(i18n.L(`nikte CLI - Ephemeral content management

A fast CLI tool for managing ephemeral content with automatic TTL-based deletion.
Upload text, files, and screenshots with optional sharing capabilities.

Usage:
  nk [command]

Commands:
  a, add [input]              Add from clipboard, screenshot, file, or text
    ├ c                       Quick clipboard shortcut
    ├ sc                      Quick screenshot shortcut
    │
    │ Flags:
    │   --permanent           Keep forever (no expiration)
    │   --ttl <duration>      Custom TTL (e.g., 1h, 7d, 30d)
    │   --public, -p          Create public share link on add
    │   --password <pass>     Password-protected share on add
    │   --encrypt, -e         Encrypt client-side (zero-knowledge)
    │   --title <text>        Social preview title (with --public)
    │   --desc <text>         Social preview description
    │
    │ Examples:
    │   nk a                 Add from clipboard
    │   nk a doc.pdf         Upload file (default: 24h TTL)
    │   nk a doc.pdf --permanent --public
    │                         Upload permanently + get share URL
    └   nk a "hello" -p     Add text + share publicly

  auth                        Authentication commands
  config [subcommand]         Manage configuration
  d, delete <id>              Delete item by ID
  extend <id>                 Extend TTL or make item permanent
  g, get <id>                 Get/download item by ID
  health                      Check system health status
  ls, list                    List all items
    └ -i, --interactive       Navigable list (arrows, copy, delete)
  rec                         Record screen to GIF, MP4, or MOV
  sh, share <id>              Share item (Pro only)
    ├ ls                      List your shares with view counts
    ├ --qr                    Print a scannable QR of the share URL
    ├ --max-views <n>         Burn-after-read: delete link after N views
    └ p <id>                  Quick public share shortcut
  trustyou                    Create a link for browser file uploads
  u, update <id> <file>       Replace item content (same ID and share URL)
  users                       List the accounts registered in nikte (owner only)
  wa                          WhatsApp messaging commands
    ├ link                    Link WhatsApp (scan QR code)
    ├ send <number> [msg]     Send a WhatsApp message
    │   └ --item <id>         Forward a nikte item by ID
    ├ ls                      Show incoming messages (live)
    ├ status                  Check link status
    └ unlink                  Unlink WhatsApp

Flags:
  -h, --help      help for nk
  -v, --version   version for nk

Use "nk [command] --help" for more information about a command.
`, `nikte CLI - Comparta archivos con un enlace

Suba archivos, textos y capturas desde la terminal y compártalos con un enlace.
Lo que sube se borra solo al vencer, a menos que lo guarde para siempre.

Uso:
  nk [comando]

Comandos:
  a, add [entrada]            Subir desde el portapapeles, captura, archivo o texto
    ├ c                       Atajo para subir el portapapeles
    ├ sc                      Atajo para tomar una captura
    │
    │ Opciones:
    │   --permanent           Guardar para siempre (sin vencimiento)
    │   --ttl <duración>      Cuánto dura (p. ej., 1h, 7d, 30d)
    │   --public, -p          Crear un enlace público al subir
    │   --password <clave>    Crear un enlace con contraseña al subir
    │   --encrypt, -e         Cifrar antes de subir (sólo usted lo abre)
    │   --title <texto>       Título de la vista previa (con --public)
    │   --desc <texto>        Descripción de la vista previa
    │
    │ Ejemplos:
    │   nk a                 Subir el portapapeles
    │   nk a doc.pdf         Subir un archivo (dura 24 h)
    │   nk a doc.pdf --permanent --public
    │                         Subir para siempre y obtener el enlace
    └   nk a "hola" -p      Subir un texto y compartirlo

  auth                        Iniciar y cerrar sesión
  config [subcomando]         Ver y cambiar la configuración
  d, delete <id>              Borrar un elemento por su ID
  extend <id>                 Alargar la duración o guardar para siempre
  g, get <id>                 Ver o descargar un elemento por su ID
  health                      Revisar que el servicio funcione
  ls, list                    Ver todos sus elementos
    └ -i, --interactive       Lista navegable (flechas, copiar, borrar)
  rec                         Grabar la pantalla en GIF, MP4 o MOV
  sh, share <id>              Compartir un elemento (sólo Pro)
    ├ ls                      Ver sus enlaces y cuántas veces se abrieron
    ├ --qr                    Mostrar un código QR del enlace
    ├ --max-views <n>         Borrar el enlace después de N vistas
    └ p <id>                  Atajo para crear un enlace público
  trustyou                    Crear un enlace para que le suban archivos
  u, update <id> <archivo>    Reemplazar el contenido (mismo ID y enlace)
  users                       Ver las cuentas registradas en nikte (sólo el dueño)
  wa                          Mensajes de WhatsApp
    ├ link                    Vincular WhatsApp (escanear código QR)
    ├ send <número> [msj]     Enviar un mensaje de WhatsApp
    │   └ --item <id>         Reenviar un elemento de nikte por su ID
    ├ ls                      Ver los mensajes que llegan (en vivo)
    ├ status                  Revisar la vinculación
    └ unlink                  Desvincular WhatsApp

Opciones:
  -h, --help      ayuda de nk
  -v, --version   versión de nk

Use "nk [comando] --help" para ver más sobre un comando.
`))
}

// exitWithError prints an error message and exits
func exitWithError(msg string) {
	fmt.Fprintln(os.Stderr, "Error:", msg)
	os.Exit(1)
}

// isYes reports whether the answer to a [y/N] question was yes, in either language.
func isYes(answer string) bool {
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes", "s", "si", "sí":
		return true
	}
	return false
}

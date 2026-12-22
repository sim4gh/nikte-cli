package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/sim4gh/nikte-cli/internal/i18n"
	"golang.org/x/term"
)

// promptPassphrase reads a hidden passphrase from the terminal. When confirm is
// true it asks a second time and verifies the two entries match.
func promptPassphrase(confirm bool) (string, error) {
	fmt.Fprint(os.Stderr, i18n.T("Passphrase: "))
	pass, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf(i18n.T("failed to read passphrase: %w"), err)
	}
	if len(pass) == 0 {
		return "", errors.New(i18n.T("passphrase cannot be empty"))
	}
	if confirm {
		fmt.Fprint(os.Stderr, i18n.T("Confirm passphrase: "))
		again, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", fmt.Errorf(i18n.T("failed to read passphrase: %w"), err)
		}
		if string(pass) != string(again) {
			return "", errors.New(i18n.T("passphrases do not match"))
		}
	}
	return string(pass), nil
}

// resolvePassphrase returns the encryption passphrase from, in order: the
// --enc-pass flag, the NIKTE_PASSPHRASE environment variable, or an interactive
// hidden prompt. confirm only applies to the interactive prompt.
func resolvePassphrase(flagVal string, confirm bool) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	if env := os.Getenv("NIKTE_PASSPHRASE"); env != "" {
		return env, nil
	}
	return promptPassphrase(confirm)
}

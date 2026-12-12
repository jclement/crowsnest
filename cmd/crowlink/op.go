package main

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// Match the read-only operations on the computer, independently of the host shim.
// Explicit options keep file, configuration and sign-in state on their owning side.
func checkOp(args []string) (string, error) {
	var words, display []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !clean.MatchString(a) {
			return "", errors.New("expected a printable 1Password argument")
		}
		if strings.HasPrefix(a, "-") {
			flag, value, inline := strings.Cut(a, "=")
			switch flag {
			case "--account", "--vault", "--format", "--fields", "--categories", "--tags", "--category", "--group", "--user", "--vaults", "--encoding", "--field":
				if !inline {
					i++
					if i == len(args) {
						return "", fmt.Errorf("%s requires a value", flag)
					}
					value = args[i]
				}
				if !clean.MatchString(value) || strings.HasPrefix(value, "-") {
					return "", errors.New("invalid option value")
				}
			case "--reveal", "--otp", "--include-archive", "--no-newline", "-n", "--help", "--version", "--no-color", "--no-coloring", "--long", "--include-licenses":
				if inline {
					return "", errors.New("unexpected option value")
				}
			default:
				return "", errors.New("unsupported 1Password option. File, session and configuration flags stay local")
			}
		} else {
			words = append(words, a)
		}
	}
	invalid := errors.New("supported commands include op signin, read, item get/list, vault get/list, document get, account get/list, user get, whoami, run and inject")
	if len(words) == 0 {
		if len(args) != 1 || (args[0] != "--version" && args[0] != "--help") {
			return "", invalid
		}
	} else {
		switch words[0] {
		case "read":
			if len(words) != 2 || !strings.HasPrefix(words[1], "op://") {
				return "", errors.New("expected op read op://vault/item/field")
			}
		case "signin":
			return "", errors.New("use plain op signin for local desktop approval. For account selection, run op signin --account on the connected computer")
		case "whoami":
			if len(words) != 1 {
				return "", invalid
			}
		default:
			if len(words) < 2 {
				return "", invalid
			}
			switch strings.Join(words[:2], " ") {
			case "item get", "item list", "document get", "vault get", "vault list", "account get", "account list", "user get":
			default:
				return "", invalid
			}
		}
	}
	for _, a := range args {
		if strings.ContainsAny(a, " \"'\\") {
			a = strconv.Quote(a)
		}
		display = append(display, a)
	}
	label := "op " + strings.Join(display, " ")
	if len(label) > 1000 {
		return "", errors.New("command too long to review")
	}
	return label, nil
}

const opHelp = `1Password via Crowsnest Connect

  op account list     Accounts configured on the connected computer
  op signin           Request local sign-in through its 1Password desktop app
  op whoami           Check the currently signed-in account
  op read op://vault/item/field

Also supports item get/list, vault get/list, document get, account get,
user get and common read flags. Run and inject operate on this host.
`

// Classify only familiar errors. Never forward arbitrary CLI output,
// which may contain account details, item content or other private data.
func opFailure(err error) error {
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("1Password CLI is missing from PATH on the connected computer")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		msg := strings.ToLower(string(exit.Stderr))
		switch {
		case strings.Contains(msg, "not signed in"), strings.Contains(msg, "no active account"), strings.Contains(msg, "not authenticated"), strings.Contains(msg, "sign in to"):
			return errors.New("1Password is not signed in on the connected computer. Run op signin, then retry op whoami")
		case strings.Contains(msg, "multiple accounts"), strings.Contains(msg, "more than one account"):
			return errors.New("choose an account with --account. Use op account list to see configured accounts")
		case strings.Contains(msg, "desktop app"), strings.Contains(msg, "integration"):
			return errors.New("check that the 1Password desktop app is unlocked and CLI integration is enabled on the connected computer")
		case strings.Contains(msg, "not found"), strings.Contains(msg, "isn't an item"):
			return errors.New("1Password could not find the requested account, vault or item")
		}
		return fmt.Errorf("1Password CLI exited with status %d on the connected computer", exit.ExitCode())
	}
	return errors.New("could not run the 1Password CLI on the connected computer")
}

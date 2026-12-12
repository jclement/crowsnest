package main

import (
	"errors"
	"fmt"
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
	invalid := errors.New("supported commands include op read, item get/list, vault get/list, document get, account get/list, user get, whoami, run and inject")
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

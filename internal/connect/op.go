package connect

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jclement/crowsnest/internal/link"
)

// Templates, env files and child processes always stay on the invoking host.
// Only an individual read with its account selector crosses Connect.
type resolver func(string) (string, error)

var reference = regexp.MustCompile("op://[^\\s\"'`<>|;,)\\]}]+")

func localOp(args []string) (int, bool) {
	i := 0
	for i < len(args) {
		switch {
		case args[i] == "--account" && i+1 < len(args):
			i += 2
		case strings.HasPrefix(args[i], "--account="):
			i++
		default:
			goto parsed
		}
	}
parsed:
	if i >= len(args) || (args[i] != "run" && args[i] != "inject") {
		return 0, false
	}
	mode, modeErr := askHost(link.Message{Kind: "op-mode"})
	if modeErr != nil {
		fmt.Fprintln(os.Stderr, modeErr)
		return 1, true
	}
	if mode.Kind == "host" {
		return runHost("op", args), true
	}
	cache := map[string]string{}
	resolve := func(ref string) (string, error) {
		if v, ok := cache[ref]; ok {
			return v, nil
		}
		cmd := append(append([]string{}, args[:i]...), "read", ref)
		reply, err := askHost(link.Message{Kind: "op", ID: mode.ID, Text: ref, Args: cmd})
		if err != nil {
			return "", err
		}
		if reply.Kind != "reply" {
			return "", errors.New("pair a computer before using the Connect resolver")
		}
		v := strings.TrimSuffix(string(reply.Data), "\n")
		cache[ref] = v
		return v, nil
	}
	var err error
	if args[i] == "inject" {
		err = inject(args[i+1:], resolve)
	} else {
		err = run(args[i+1:], resolve)
	}
	if err == nil {
		return 0, true
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), true
	}
	fmt.Fprintln(os.Stderr, "op:", err)
	return 1, true
}

func inject(args []string, resolve resolver) error {
	var in, out string
	force := false
	for len(args) > 0 {
		flag, val, inline := strings.Cut(args[0], "=")
		args = args[1:]
		switch flag {
		case "-f", "--force":
			force = true
			continue
		case "-i", "--in-file", "-o", "--out-file":
		default:
			return errors.New("usage: op inject [-i template] [-o output] [-f]")
		}
		if !inline {
			if len(args) == 0 {
				return errors.New("missing file name")
			}
			val = args[0]
			args = args[1:]
		}
		if flag == "-i" || flag == "--in-file" {
			in = val
		} else {
			out = val
		}
	}
	input := os.Stdin
	if in != "" && in != "-" {
		f, err := os.Open(in) //nolint:gosec // local caller's template
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		input = f
	}
	raw, err := io.ReadAll(io.LimitReader(input, (8<<20)+1))
	if err != nil {
		return err
	}
	if len(raw) > 8<<20 {
		return errors.New("template larger than 8 MiB")
	}
	filled, err := fill(string(raw), resolve)
	if err != nil {
		return err
	}
	if out == "" || out == "-" {
		_, err = io.WriteString(os.Stdout, filled)
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(out), ".inject-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = io.WriteString(f, filled)
	closed := f.Close()
	if err != nil {
		return err
	}
	if closed != nil {
		return closed
	}
	if force {
		return os.Rename(f.Name(), out)
	}
	return os.Link(f.Name(), out)
}

func fill(template string, resolve resolver) (string, error) {
	var failed error
	result := reference.ReplaceAllStringFunc(template, func(ref string) string {
		if failed != nil {
			return ""
		}
		var value string
		value, failed = resolve(ref)
		return value
	})
	if failed != nil {
		return "", failed
	}
	return result, nil
}

func run(args []string, resolve resolver) error {
	values := map[string]string{}
	for _, pair := range os.Environ() {
		k, v, _ := strings.Cut(pair, "=")
		values[k] = v
	}
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		flag, path, inline := strings.Cut(args[0], "=")
		args = args[1:]
		if flag == "--" {
			break
		}
		if flag == "--no-masking" {
			continue
		}
		if flag != "--env-file" {
			return errors.New("usage: op run [--env-file path] -- command")
		}
		if !inline {
			if len(args) == 0 {
				return errors.New("missing env file")
			}
			path = args[0]
			args = args[1:]
		}
		data, err := os.ReadFile(path) //nolint:gosec // local caller's env file
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
			if !ok || strings.TrimSpace(k) == "" {
				return errors.New("expected NAME=value in env file")
			}
			v = strings.TrimSpace(v)
			if len(v) >= 2 && (v[0] == '"' || v[0] == 39) && v[len(v)-1] == v[0] {
				v = v[1 : len(v)-1]
			}
			values[strings.TrimSpace(k)] = v
		}
	}
	if len(args) == 0 {
		return errors.New("expected command after op run --")
	}
	cmd := exec.Command(args[0], args[1:]...) //nolint:gosec // explicit local command, never received over the network
	for key, value := range values {
		if strings.HasPrefix(value, "op://") {
			resolved, err := resolve(value)
			if err != nil {
				return err
			}
			value = resolved
		}
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	cmd.Stdout, cmd.Stderr, cmd.Stdin = os.Stdout, os.Stderr, os.Stdin
	return cmd.Run()
}

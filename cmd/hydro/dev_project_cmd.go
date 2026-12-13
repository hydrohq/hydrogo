package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// devService is a side process started next to the server: NAME=COMMAND.
type devService struct {
	name string
	argv []string
}

// splitDevArgs takes the --service flags out of args and returns the rest,
// which goes to `hydro serve --dev` unchanged.
func splitDevArgs(args []string) (services []devService, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		value, ok := "", false
		switch {
		case args[i] == "--service" || args[i] == "-service":
			if i+1 >= len(args) {
				return nil, nil, errors.New("--service needs NAME=COMMAND")
			}
			i++
			value, ok = args[i], true
		case strings.HasPrefix(args[i], "--service="):
			value, ok = strings.TrimPrefix(args[i], "--service="), true
		}
		if !ok {
			rest = append(rest, args[i])
			continue
		}
		name, command, found := strings.Cut(value, "=")
		argv := strings.Fields(command)
		if !found || name == "" || len(argv) == 0 {
			return nil, nil, fmt.Errorf("--service %q: expected NAME=COMMAND, for example ledger=go run ./automation", value)
		}
		services = append(services, devService{name: name, argv: argv})
	}
	return services, rest, nil
}

func hasConfigFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--config" || arg == "-config" || strings.HasPrefix(arg, "--config=") || strings.HasPrefix(arg, "-config=") {
			return true
		}
	}
	return false
}

// prefixWriter writes complete lines to out, each marked with the process name.
type prefixWriter struct {
	mu     *sync.Mutex
	out    io.Writer
	prefix string
	part   []byte
}

func (w *prefixWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.part = append(w.part, p...)
	for {
		end := bytes.IndexByte(w.part, '\n')
		if end < 0 {
			break
		}
		fmt.Fprintf(w.out, "%s %s\n", w.prefix, w.part[:end])
		w.part = w.part[end+1:]
	}
	return len(p), nil
}

func stripNoBuildFlag(args []string) (bool, []string) {
	noBuild := false
	clean := make([]string, 0, len(args))
	for _, arg := range args {
		switch arg {
		case "--no-build", "-no-build", "--no-build=true", "-no-build=true":
			noBuild = true
		case "--no-build=false", "-no-build=false":
			noBuild = false
		default:
			clean = append(clean, arg)
		}
	}
	return noBuild, clean
}

func stripWatchFlags(args []string) (watch bool, poll time.Duration, clean []string, err error) {
	watch = true
	poll = 600 * time.Millisecond
	clean = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--watch" || arg == "-watch":
			watch = true
		case strings.HasPrefix(arg, "--watch=") || strings.HasPrefix(arg, "-watch="):
			val := strings.SplitN(arg, "=", 2)[1]
			b, perr := strconv.ParseBool(val)
			if perr != nil {
				return false, 0, nil, fmt.Errorf("invalid --watch value %q: %w", val, perr)
			}
			watch = b
		case arg == "--poll" || arg == "-poll":
			if i+1 >= len(args) {
				return false, 0, nil, errors.New("--poll requires a duration")
			}
			i++
			d, derr := time.ParseDuration(args[i])
			if derr != nil || d <= 0 {
				return false, 0, nil, fmt.Errorf("invalid --poll duration %q", args[i])
			}
			poll = d
		case strings.HasPrefix(arg, "--poll=") || strings.HasPrefix(arg, "-poll="):
			val := strings.SplitN(arg, "=", 2)[1]
			d, derr := time.ParseDuration(val)
			if derr != nil || d <= 0 {
				return false, 0, nil, fmt.Errorf("invalid --poll duration %q", val)
			}
			poll = d
		default:
			clean = append(clean, arg)
		}
	}
	return watch, poll, clean, nil
}

// projectWatchFingerprint hashes modtime + size of project YAML/template/CSS/extension
// files so `hydro dev` can restart the child server on declarative edits.
func projectWatchFingerprint(root string) string {
	var paths []string
	for _, single := range []string{"config.yaml", "hydro.build.yaml", "admin-theme.css"} {
		p := filepath.Join(root, single)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			paths = append(paths, p)
		}
	}
	if matches, err := filepath.Glob(filepath.Join(root, "*.css")); err == nil {
		paths = append(paths, matches...)
	}
	for _, dir := range []string{"content-types", "templates", "workflows", "extensions"} {
		base := filepath.Join(root, dir)
		if _, err := os.Stat(base); err != nil {
			continue
		}
		_ = filepath.WalkDir(base, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if d.IsDir() {
				if d.Name() == ".git" || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			switch strings.ToLower(filepath.Ext(d.Name())) {
			case ".yaml", ".yml", ".html", ".css", ".js", ".ts", ".svelte":
				paths = append(paths, p)
			}
			return nil
		})
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil {
			_, _ = fmt.Fprintf(h, "%s:%d:%d\n", p, info.Size(), info.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// projectDevCommand runs the server (`hydro serve --dev`) and the side
// services of a project made with hydro new in one terminal, with prefixed
// output. Ctrl-C stops all of them; if one exits, so do the others.
// When hydro.build.yaml is present and --no-build is omitted, it builds the
// custom binary first and launches that binary instead of stock hydro.
//
//	hydro dev [--no-build] [--service ledger="go run ./automation"] [serve flags]
//
// A service command is split on spaces (no shell quoting); put anything more
// complex in a script. Without --config, config.yaml is used.
func projectDevCommand(args []string, stdout, stderr io.Writer) error {
	services, rest, err := splitDevArgs(args)
	if err != nil {
		return err
	}
	noBuild, rest := stripNoBuildFlag(rest)
	watch, poll, rest, err := stripWatchFlags(rest)
	if err != nil {
		return err
	}
	if !hasConfigFlag(rest) {
		rest = append([]string{"--config", "config.yaml"}, rest...)
	}
	cwd, _ := os.Getwd()
	serverExe, err := os.Executable()
	if err != nil {
		return err
	}
	if !noBuild && cwd != "" {
		if manifestPath, manifest, hasManifest, mErr := resolveBuildManifest("", cwd); mErr != nil {
			return mErr
		} else if hasManifest {
			if stdout != nil {
				_, _ = fmt.Fprintf(stdout, "[hydro] building custom binary from %s...\n", filepath.Base(manifestPath))
			}
			if bErr := buildCommand([]string{"--manifest", manifestPath}, stdout, stderr); bErr != nil {
				return bErr
			}
			rawOut := strings.TrimSpace(manifest.Output)
			if rawOut == "" {
				rawOut = defaultHydroBinaryName()
			}
			if !filepath.IsAbs(rawOut) {
				rawOut = filepath.Join(filepath.Dir(manifestPath), rawOut)
			}
			serverExe = rawOut
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var mu sync.Mutex
	sideResults := make(chan error, len(services))
	for _, process := range services {
		command := exec.CommandContext(ctx, process.argv[0], process.argv[1:]...) // #nosec G204 -- developer-configured dev --service
		command.Stdout = &prefixWriter{mu: &mu, out: stdout, prefix: "[" + process.name + "]"}
		command.Stderr = &prefixWriter{mu: &mu, out: stderr, prefix: "[" + process.name + "]"}
		command.Cancel = func() error {
			if err := command.Process.Signal(os.Interrupt); err != nil {
				return command.Process.Kill()
			}
			return nil
		}
		command.WaitDelay = 5 * time.Second
		if err := command.Start(); err != nil {
			cancel()
			return fmt.Errorf("start %s: %w", process.name, err)
		}
		go func(name string) {
			err := command.Wait()
			select {
			case <-ctx.Done():
			case <-time.After(300 * time.Millisecond):
			}
			if err != nil && ctx.Err() == nil {
				err = fmt.Errorf("%s stopped: %w", name, err)
			} else {
				err = nil
			}
			sideResults <- err
		}(process.name)
	}

	lastFingerprint := ""
	if watch && cwd != "" {
		lastFingerprint = projectWatchFingerprint(cwd)
	}

	for {
		childCtx, childCancel := context.WithCancel(ctx)
		hydroCmd := exec.CommandContext(childCtx, serverExe, append([]string{"serve", "--dev"}, rest...)...) // #nosec G204 -- local hydro binary
		hydroCmd.Stdout = &prefixWriter{mu: &mu, out: stdout, prefix: "[hydro]"}
		hydroCmd.Stderr = &prefixWriter{mu: &mu, out: stderr, prefix: "[hydro]"}
		hydroCmd.Cancel = func() error {
			if err := hydroCmd.Process.Signal(os.Interrupt); err != nil {
				return hydroCmd.Process.Kill()
			}
			return nil
		}
		hydroCmd.WaitDelay = 5 * time.Second
		if err := hydroCmd.Start(); err != nil {
			childCancel()
			cancel()
			return fmt.Errorf("start hydro: %w", err)
		}

		reloading := false
		var reloadMu sync.Mutex
		if watch && cwd != "" {
			go func() {
				ticker := time.NewTicker(poll)
				defer ticker.Stop()
				for {
					select {
					case <-childCtx.Done():
						return
					case <-ticker.C:
						next := projectWatchFingerprint(cwd)
						if next != lastFingerprint {
							lastFingerprint = next
							reloadMu.Lock()
							reloading = true
							reloadMu.Unlock()
							if stdout != nil {
								_, _ = fmt.Fprintln(stdout, "[hydro] change detected, reloading...")
							}
							childCancel()
							return
						}
					}
				}
			}()
		}

		waitCh := make(chan error, 1)
		go func() { waitCh <- hydroCmd.Wait() }()

		var runErr error
		select {
		case sideErr := <-sideResults:
			childCancel()
			<-waitCh
			cancel()
			return sideErr
		case runErr = <-waitCh:
			childCancel()
		}

		reloadMu.Lock()
		shouldReload := reloading && ctx.Err() == nil
		reloadMu.Unlock()
		if shouldReload {
			continue
		}
		cancel()
		for range services {
			<-sideResults
		}
		if ctx.Err() != nil {
			return nil
		}
		if runErr != nil {
			return fmt.Errorf("hydro stopped: %w", runErr)
		}
		return errors.New("hydro stopped")
	}
}

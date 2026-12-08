package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"ai-usage-tracker/internal/agent"
	"ai-usage-tracker/internal/spool"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "enroll":
		enroll(os.Args[2:])
	case "run":
		run(os.Args[2:])
	case "setup":
		configure(os.Args[2:])
	case "service":
		serviceCommand(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func enroll(args []string) {
	flags := flag.NewFlagSet("enroll", flag.ExitOnError)
	api := flags.String("api", "", "tracker URL")
	code := flags.String("code", "", "one-time enrollment code")
	name := flags.String("name", "", "name of this device")
	out := flags.String("out", "", "file the token is written to")
	_ = flags.Parse(args)
	if *api == "" || *code == "" || *name == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "enroll requires --api, --code, --name and --out")
		os.Exit(2)
	}
	result, err := agent.Enroll(context.Background(), nil, *api, *code, *name)
	if err != nil {
		fmt.Fprintln(os.Stderr, "enrollment refused")
		os.Exit(1)
	}
	if err := os.WriteFile(*out, []byte(result.Token+"\n"), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "could not write the token")
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "device %s\n", result.DeviceID)
}

func run(args []string) {
	flags := flag.NewFlagSet("run", flag.ExitOnError)
	api := flags.String("api", "", "tracker URL")
	tokenFile := flags.String("token-file", "", "device token file")
	spoolPath := flags.String("spool", "spool.json", "local queue")
	adoptLegacy := flags.Bool("adopt-legacy-queue", false, "confirm the original server and device token for a legacy queue")
	claudeFile := flags.String("claude-file", "", "local Claude usage file")
	codexDir := flags.String("codex-dir", "", "Codex rollouts directory")
	_ = flags.Parse(args)
	explicit := false
	flags.Visit(func(*flag.Flag) {
		explicit = true
	})
	if *adoptLegacy && flags.NFlag() == 1 {
		explicit = false
	}
	paths, pathErr := agent.DefaultPaths()
	saved := agent.File{}
	if pathErr == nil {
		loaded, err := agent.Load(paths.Config)
		if err == nil {
			saved = loaded
		} else if explicit == false && !os.IsNotExist(err) {
			fmt.Fprintln(os.Stderr, "configuration unreadable")
			os.Exit(1)
		}
	}
	switch chooseRun(explicit, saved, terminal()) {
	case modeFlags:
		if *api == "" || *tokenFile == "" || (*claudeFile == "" && *codexDir == "") {
			fmt.Fprintln(os.Stderr, "run requires --api, --token-file and at least one source")
			os.Exit(2)
		}
		os.Exit(runOnce(context.Background(), agent.File{
			API: *api, TokenFile: *tokenFile, Spool: *spoolPath, ClaudeFile: *claudeFile, CodexDir: *codexDir,
		}, *adoptLegacy))
		return
	case modeExecute:
		if *adoptLegacy {
			os.Exit(runOnce(context.Background(), saved, true))
		}
		executeLoop(saved)
		return
	case modeNeedTerminal:
		fmt.Fprintln(os.Stderr, "Run in a terminal to configure the agent, or pass --api, --token-file and a source.")
		os.Exit(2)
	}
	if pathErr != nil {
		fmt.Fprintln(os.Stderr, "could not find the local configuration")
		os.Exit(1)
	}
	finishSetup(saved, paths, false)
}

func configure(args []string) {
	flags := flag.NewFlagSet("setup", flag.ExitOnError)
	reenroll := flags.Bool("reenroll", false, "enroll again even when the server address has not changed")
	_ = flags.Parse(args)
	if !terminal() {
		fmt.Fprintln(os.Stderr, "setup needs a terminal.")
		os.Exit(2)
	}
	paths, err := agent.DefaultPaths()
	if err != nil {
		fmt.Fprintln(os.Stderr, "could not find the local configuration")
		os.Exit(1)
	}
	saved, err := agent.Load(paths.Config)
	if err != nil && !os.IsNotExist(err) {
		fmt.Fprintln(os.Stderr, "configuration unreadable")
		os.Exit(1)
	}
	finishSetup(saved, paths, *reenroll)
}

func finishSetup(saved agent.File, paths agent.Paths, reenroll bool) {
	file, code, name, err := openWizard(saved, paths, reenroll)
	if errors.Is(err, errWizardCancelled) {
		fmt.Fprintln(os.Stderr, "setup cancelled")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "setup incomplete")
		os.Exit(1)
	}
	previousAPI := saved.API
	if previousAPI == "" {
		previousAPI = file.API
	}
	if unknown, err := spool.NeedsLegacyOwner(file.Spool, previousAPI); err != nil || unknown {
		fmt.Fprintln(os.Stderr, "legacy queue has no confirmed enrollment; use run --adopt-legacy-queue with the original server and device token")
		os.Exit(1)
	}
	if code != "" {
		result, err := agent.Enroll(context.Background(), nil, file.API, code, name)
		if err != nil {
			fmt.Fprintln(os.Stderr, "enrollment refused")
			os.Exit(1)
		}
		file.TokenFile, err = saveEnrollmentToken(paths.Token, result.Token)
		if err != nil {
			fmt.Fprintln(os.Stderr, "could not write the token")
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "device %s\n", result.DeviceID)
	}
	if err := agent.Save(paths.Config, file); err != nil {
		fmt.Fprintln(os.Stderr, "could not write the configuration")
		os.Exit(1)
	}
	noteInstalledService()
	execute(file)
}

func execute(file agent.File) {
	os.Exit(runOnce(context.Background(), file, false))
}

func saveEnrollmentToken(base, token string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(base), 0o700); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(filepath.Dir(base), filepath.Base(base)+".*")
	if err != nil {
		return "", err
	}
	_, writeErr := file.WriteString(token + "\n")
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

func runOnce(ctx context.Context, file agent.File, adopt bool) int {
	result, err := runFile(ctx, file, adopt)
	return report(result, err)
}

func runFile(ctx context.Context, file agent.File, adopt bool) (agent.Result, error) {
	raw, err := os.ReadFile(file.TokenFile)
	if err != nil {
		return agent.Result{}, errToken
	}
	return agent.Run(ctx, agent.Config{
		API:          file.API,
		Token:        string(trim(raw)),
		SpoolPath:    file.Spool,
		AdoptQueue:   adopt,
		ClaudeFile:   file.ClaudeFile,
		CodexDir:     file.CodexDir,
		CodexCommand: codexBinary(file.CodexDir),
		AgyCommand:   file.AgyCommand,
		Now:          time.Now().UTC(),
	})
}

func report(result agent.Result, err error) int {
	if result.NotQueued > 0 {
		fmt.Fprintf(os.Stderr, "new batch not queued (%d observations); previous queue preserved\n", result.NotQueued)
	}
	if result.Dropped > 0 {
		fmt.Fprintf(os.Stderr, "oldest queued observations dropped (%d); newest kept\n", result.Dropped)
	}
	if result.CodexLive == "read" {
		fmt.Fprintln(os.Stderr, "codex: read live from the local command")
	}
	if result.CodexLive == "fallback" {
		fmt.Fprintln(os.Stderr, "codex: live read unavailable, kept the file observation")
	}
	if result.AgyLive == "read" {
		fmt.Fprintln(os.Stderr, "antigravity: read live from the local command")
	}
	if result.AgyLive == "miss" {
		fmt.Fprintln(os.Stderr, "antigravity: live read unavailable, no new sample from this provider")
	}
	for _, line := range outcomeLines(result.Outcomes) {
		fmt.Fprintln(os.Stderr, line)
	}
	if errors.Is(err, errToken) {
		fmt.Fprintln(os.Stderr, "token unreadable")
		return 1
	}
	if errors.Is(err, spool.ErrUnowned) {
		fmt.Fprintln(os.Stderr, "legacy queue preserved; use run --adopt-legacy-queue with the original server and device token")
		return 2
	}
	if err != nil && !result.Blocked {
		fmt.Fprintln(os.Stderr, "send incomplete; the local queue was kept")
		return 1
	}
	if result.Blocked {
		fmt.Fprintln(os.Stderr, "device revoked; the queue will not be resent with this credential")
		return 3
	}
	fmt.Fprintf(os.Stderr, "total accepted=%d duplicate=%d rejected=%d pending=%d\n", result.Accepted, result.Duplicate, result.Rejected, result.Pending)
	return 0
}

// outcomeLines writes one line per item: provider, kind, status and, if any, the code.
func outcomeLines(outcomes []agent.Outcome) []string {
	lines := make([]string, 0, len(outcomes))
	for _, outcome := range outcomes {
		provider := outcome.Provider
		if provider == "" {
			provider = "unknown"
		}
		line := fmt.Sprintf("%s %s %s", provider, outcome.Kind, outcome.Status)
		if outcome.Code != "" {
			line += " code=" + outcome.Code
		}
		lines = append(lines, line)
	}
	return lines
}

func codexBinary(dir string) string {
	if dir == "" {
		return ""
	}
	return "codex"
}

func trim(raw []byte) []byte {
	start := 0
	end := len(raw)
	for start < end && (raw[start] == ' ' || raw[start] == '\n' || raw[start] == '\r' || raw[start] == '\t') {
		start++
	}
	for end > start && (raw[end-1] == ' ' || raw[end-1] == '\n' || raw[end-1] == '\r' || raw[end-1] == '\t') {
		end--
	}
	return raw[start:end]
}

func usage() {
	name := filepath.Base(os.Args[0])
	fmt.Fprintf(os.Stderr, "usage: %s enroll | %s run | %s setup | %s service\n", name, name, name, name)
}

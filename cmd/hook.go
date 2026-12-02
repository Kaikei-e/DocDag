package cmd

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/render"
)

const (
	envClaudeProjectDir = "CLAUDE_PROJECT_DIR"
	envHookStrict       = "DOCDAG_HOOK_STRICT"
	envPluginData       = "PLUGIN_DATA"

	claudeHookStateSubdir = "docdag-claude-hooks"
	agyHookStateSubdir    = "docdag-agy-hooks"
)

var hookChdirMu sync.Mutex

func hookGroupRunE(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return usageErr("unknown command %q for %q", args[0], cmd.CommandPath())
	}
	return cmd.Help()
}

func newHookCmd() *cobra.Command {
	hookCmd := &cobra.Command{
		Use:   "hook",
		Short: "Run editor and agent hook handlers",
		Long: "Handle Claude Code and Antigravity hook events in-process by reading\n" +
			"the hook payload JSON from stdin and enforcing each host's stdout, stderr,\n" +
			"and exit-code contract.",
		RunE: hookGroupRunE,
	}
	hookCmd.AddCommand(
		newHookClaudeCmd(),
		newHookAgyCmd(),
	)
	return hookCmd
}

func newHookClaudeCmd() *cobra.Command {
	claudeCmd := &cobra.Command{
		Use:   "claude",
		Short: "Handle Claude Code hook events",
		RunE:  hookGroupRunE,
	}
	claudeCmd.AddCommand(
		&cobra.Command{
			Use:   "session-start",
			Short: "Handle Claude Code SessionStart hook",
			Args:  cobra.NoArgs,
			RunE:  runHookClaudeSessionStart,
		},
		&cobra.Command{
			Use:   "pre-tool-use",
			Short: "Handle Claude Code PreToolUse hook",
			Args:  cobra.NoArgs,
			RunE:  runHookClaudePreToolUse,
		},
		&cobra.Command{
			Use:   "post-tool-use",
			Short: "Handle Claude Code PostToolUse hook",
			Args:  cobra.NoArgs,
			RunE:  runHookClaudePostToolUse,
		},
	)
	return claudeCmd
}

func newHookAgyCmd() *cobra.Command {
	agyCmd := &cobra.Command{
		Use:   "agy",
		Short: "Handle Antigravity hook events",
		RunE:  hookGroupRunE,
	}
	agyCmd.AddCommand(
		&cobra.Command{
			Use:   "session-start",
			Short: "Handle Antigravity SessionStart hook",
			Args:  cobra.NoArgs,
			RunE:  runHookAgySessionStart,
		},
		&cobra.Command{
			Use:   "post-tool-use",
			Short: "Handle Antigravity PostToolUse hook",
			Args:  cobra.NoArgs,
			RunE:  runHookAgyPostToolUse,
		},
		&cobra.Command{
			Use:   "post-invocation",
			Short: "Handle Antigravity PostInvocation hook",
			Args:  cobra.NoArgs,
			RunE:  runHookAgyPostInvocation,
		},
	)
	return agyCmd
}

type claudePreToolPayload struct {
	SessionID string `json:"session_id"`
	Cwd       string `json:"cwd"`
	ToolName  string `json:"tool_name"`
	ToolInput struct {
		Command  string `json:"command"`
		FilePath string `json:"file_path"`
		Path     string `json:"path"`
		Pattern  string `json:"pattern"`
		Glob     string `json:"glob"`
	} `json:"tool_input"`
}

type claudePostToolPayload struct {
	Cwd       string `json:"cwd"`
	ToolName  string `json:"tool_name"`
	ToolInput struct {
		FilePath string `json:"file_path"`
	} `json:"tool_input"`
}

type claudePreToolResponse struct {
	HookSpecificOutput claudePreToolOutput `json:"hookSpecificOutput"`
}

type claudePreToolOutput struct {
	HookEventName            string `json:"hookEventName"`
	AdditionalContext        string `json:"additionalContext,omitempty"`
	PermissionDecision       string `json:"permissionDecision,omitempty"`
	PermissionDecisionReason string `json:"permissionDecisionReason,omitempty"`
}

type agySessionStartPayload struct {
	Cwd            string   `json:"cwd"`
	WorkspacePaths []string `json:"workspacePaths"`
}

type agyPostToolPayload struct {
	ConversationID string   `json:"conversationId"`
	Cwd            string   `json:"cwd"`
	WorkspacePaths []string `json:"workspacePaths"`
	ToolCall       struct {
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"toolCall"`
}

type agyPostInvocationPayload struct {
	ConversationID string `json:"conversationId"`
}

type agyInjectResponse struct {
	InjectSteps []agyInjectStep `json:"injectSteps"`
}

type agyInjectStep struct {
	SystemMessage agySystemMessage `json:"systemMessage"`
}

type agySystemMessage struct {
	SystemMessage string `json:"systemMessage"`
}

func runHookClaudeSessionStart(cmd *cobra.Command, _ []string) error {
	var payload struct {
		Cwd string `json:"cwd"`
	}
	_ = decodeStdinJSON(cmd.InOrStdin(), &payload)
	root := resolveClaudeRoot(payload.Cwd)
	if root == "" {
		return nil
	}
	msg := runSessionStartPrime(root)
	if msg != "" {
		fmt.Fprintln(cmd.OutOrStdout(), msg)
	}
	return nil
}

func runHookClaudePreToolUse(cmd *cobra.Command, _ []string) error {
	var payload claudePreToolPayload
	if !decodeStdinJSON(cmd.InOrStdin(), &payload) {
		return nil
	}
	root := resolveClaudeRoot(payload.Cwd)
	if root == "" {
		return nil
	}
	sessionID := sanitizeHookID(payload.SessionID)

	if payload.ToolName == "Bash" {
		cmdStr := payload.ToolInput.Command
		if strings.TrimSpace(cmdStr) == "" {
			return nil
		}
		ph, ok := matchHookHintCommand(cmdStr, root)
		if !ok || ph.Hint == "" {
			return nil
		}
		// Never deduplicate strict denials, or a retry would bypass the gate.
		if os.Getenv(envHookStrict) == "1" {
			return writeHookJSON(cmd.OutOrStdout(), claudePreToolResponse{
				HookSpecificOutput: claudePreToolOutput{
					HookEventName:            "PreToolUse",
					PermissionDecision:       "deny",
					PermissionDecisionReason: ph.Hint,
				},
			})
		}
		hintKey := "cmd:" + ph.Command + ":" + ph.Path
		if sessionID != "" && !recordHintIfNew(claudeHintedPath(sessionID), hintKey) {
			return nil
		}
		return writeHookJSON(cmd.OutOrStdout(), claudePreToolResponse{
			HookSpecificOutput: claudePreToolOutput{
				HookEventName:     "PreToolUse",
				AdditionalContext: ph.Hint,
			},
		})
	}

	var target string
	switch payload.ToolName {
	case "Read":
		target = payload.ToolInput.FilePath
	case "Glob":
		target = globTarget(payload.ToolInput.Path, payload.ToolInput.Pattern)
	case "Grep":
		target = payload.ToolInput.Path
		if target == "" {
			target = payload.ToolInput.Glob
		}
	default:
		return nil
	}
	if strings.TrimSpace(target) == "" {
		return nil
	}

	ph, ok := matchHookHint(target, root)
	if !ok || ph.Hint == "" {
		return nil
	}
	hintKey := "read:" + ph.Path
	if sessionID != "" && !recordHintIfNew(claudeHintedPath(sessionID), hintKey) {
		return nil
	}
	return writeHookJSON(cmd.OutOrStdout(), claudePreToolResponse{
		HookSpecificOutput: claudePreToolOutput{
			HookEventName:     "PreToolUse",
			AdditionalContext: ph.Hint,
		},
	})
}

func runHookClaudePostToolUse(cmd *cobra.Command, _ []string) error {
	var payload claudePostToolPayload
	if !decodeStdinJSON(cmd.InOrStdin(), &payload) {
		return nil
	}
	root := resolveClaudeRoot(payload.Cwd)
	if root == "" {
		return nil
	}
	msg, isIssue := runEditCheck(root, payload.ToolInput.FilePath)
	if !isIssue {
		return nil
	}
	fmt.Fprintln(cmd.ErrOrStderr(), msg)
	// Claude Code blocks and surfaces stderr to the model only on exit code 2.
	return &cliError{code: exitUsage}
}

func runHookAgySessionStart(cmd *cobra.Command, _ []string) error {
	var payload agySessionStartPayload
	if !decodeStdinJSON(cmd.InOrStdin(), &payload) {
		fmt.Fprintln(cmd.OutOrStdout(), "{}")
		return nil
	}
	root := resolveAgyRoot(payload.Cwd, payload.WorkspacePaths)
	if root == "" {
		fmt.Fprintln(cmd.OutOrStdout(), "{}")
		return nil
	}
	msg := runSessionStartPrime(root)
	if msg == "" {
		fmt.Fprintln(cmd.OutOrStdout(), "{}")
		return nil
	}
	return writeAgyInject(cmd.OutOrStdout(), msg)
}

func runHookAgyPostToolUse(cmd *cobra.Command, _ []string) error {
	// Antigravity requires PostToolUse stdout to always be {}.
	defer fmt.Fprintln(cmd.OutOrStdout(), "{}")

	var payload agyPostToolPayload
	if !decodeStdinJSON(cmd.InOrStdin(), &payload) {
		return nil
	}
	root := resolveAgyRoot(payload.Cwd, payload.WorkspacePaths)
	if root == "" {
		return nil
	}
	convID := sanitizeHookID(payload.ConversationID)
	if convID == "" {
		return nil
	}
	stateDir := hookStateDir(agyHookStateSubdir)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil
	}
	pendingFile := filepath.Join(stateDir, convID+".pending")
	hintedFile := filepath.Join(stateDir, convID+".hinted")

	switch payload.ToolCall.Name {
	case "edit_file", "write_file", "replace_file_content", "multi_replace_file_content", "write_to_file":
		filePath := firstStringField(payload.ToolCall.Args, "Path", "TargetFile", "path", "file_path")
		if msg, isIssue := runEditCheck(root, filePath); isIssue {
			appendPending(pendingFile, msg)
		}
	case "read_file", "view_file", "find_by_name", "grep_search":
		target := firstStringField(payload.ToolCall.Args, "Path", "AbsolutePath", "SearchDirectory", "SearchPath", "path")
		if strings.TrimSpace(target) == "" {
			return nil
		}
		ph, ok := matchHookHint(target, root)
		if !ok || ph.Hint == "" {
			return nil
		}
		hintKey := "read:" + ph.Path
		if recordHintIfNew(hintedFile, hintKey) {
			appendPending(pendingFile, ph.Hint)
		}
	case "run_command":
		cmdStr := firstStringField(payload.ToolCall.Args, "CommandLine", "command")
		if strings.TrimSpace(cmdStr) == "" {
			return nil
		}
		ph, ok := matchHookHintCommand(cmdStr, root)
		if !ok || ph.Hint == "" {
			return nil
		}
		hintKey := "cmd:" + ph.Command + ":" + ph.Path
		if recordHintIfNew(hintedFile, hintKey) {
			appendPending(pendingFile, ph.Hint)
		}
	}
	return nil
}

func runHookAgyPostInvocation(cmd *cobra.Command, _ []string) error {
	var payload agyPostInvocationPayload
	if !decodeStdinJSON(cmd.InOrStdin(), &payload) {
		fmt.Fprintln(cmd.OutOrStdout(), "{}")
		return nil
	}
	convID := sanitizeHookID(payload.ConversationID)
	if convID == "" {
		fmt.Fprintln(cmd.OutOrStdout(), "{}")
		return nil
	}
	pendingFile := filepath.Join(hookStateDir(agyHookStateSubdir), convID+".pending")
	msg := drainPending(pendingFile)
	if msg == "" {
		fmt.Fprintln(cmd.OutOrStdout(), "{}")
		return nil
	}
	return writeAgyInject(cmd.OutOrStdout(), msg)
}

func runSessionStartPrime(root string) string {
	if !hasCorpusCandidate(root) {
		return ""
	}
	code, stdout, stderr := runInProcess(root, "prime")
	if code == exitOK {
		return strings.TrimRight(stdout, "\r\n")
	}
	if first := firstLine(stderr); first != "" {
		return fmt.Sprintf("docdag validate: exited %d: %s", code, first)
	}
	return fmt.Sprintf("docdag validate: exited %d", code)
}

func runEditCheck(root, filePath string) (string, bool) {
	if strings.TrimSpace(filePath) == "" {
		return "", false
	}
	if filepath.Base(filePath) == config.DefaultConfigFile {
		absCfg := normalizeDir(resolveAbsPath(root, filePath))
		workDir := normalizeDir(root)
		if cfgDir := filepath.Dir(absCfg); isExistingDir(cfgDir) {
			workDir = cfgDir
		}
		code, stdout, stderr := runInProcess(workDir, "lint", "--config", absCfg)
		switch code {
		case exitOK:
			return "", false
		case exitFailure, exitLintWarn:
			if msg := strings.TrimRight(stdout, "\r\n"); msg != "" {
				return msg, true
			}
			return "", false
		default:
			if msg := strings.TrimRight(stderr, "\r\n"); msg != "" {
				return msg, true
			}
			return fmt.Sprintf("docdag hook: docdag exited %d, run docdag lint to see why", code), true
		}
	}

	if filepath.Ext(filePath) != ".md" {
		return "", false
	}

	absFile := normalizeDir(resolveAbsPath(root, filePath))
	stopRoot := findStopRoot(root)
	cfgPath := findNearestConfig(filepath.Dir(absFile), stopRoot)

	var (
		workDir string
		args    []string
	)
	if cfgPath != "" {
		workDir = filepath.Dir(cfgPath)
		args = []string{"validate", "--config", cfgPath, "--touching", absFile, "--if-managed"}
	} else {
		workDir = normalizeDir(root)
		args = []string{"validate", "--touching", absFile, "--if-managed"}
	}

	code, stdout, stderr := runInProcess(workDir, args...)
	switch code {
	case exitOK:
		return "", false
	case exitFailure:
		// validate exits 1 for the whole corpus; empty stdout means --touching
		// found nothing touching the edited file.
		if msg := strings.TrimRight(stdout, "\r\n"); msg != "" {
			return msg, true
		}
		return "", false
	default:
		if msg := strings.TrimRight(stderr, "\r\n"); msg != "" {
			return msg, true
		}
		return fmt.Sprintf("docdag hook: docdag exited %d, run docdag validate to see why", code), true
	}
}

func runInProcess(workDir string, args ...string) (int, string, string) {
	hookChdirMu.Lock()
	defer hookChdirMu.Unlock()

	orig, err := os.Getwd()
	if err == nil {
		if chErr := os.Chdir(workDir); chErr != nil {
			return exitIO, "", fmt.Sprintf("Error: chdir %s: %v\n", workDir, chErr)
		}
		defer func() { _ = os.Chdir(orig) }()
	}

	var out, errOut bytes.Buffer
	root := newRootCmd()
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	runErr := root.Execute()
	if runErr != nil && runErr.Error() != "" {
		fmt.Fprintf(&errOut, "Error: %v\n", runErr)
	}
	return exitCode(runErr), out.String(), errOut.String()
}

type resolvedHookCorpus struct {
	ok            bool
	cfg           config.Config
	normConfigDir string
}

func matchHookHint(target, projectRoot string) (render.PrimeHint, bool) {
	return matchHookHintAt(target, projectRoot, projectRoot, nil)
}

func matchHookHintAt(target, workDir, projectRoot string, cache map[string]resolvedHookCorpus) (render.PrimeHint, bool) {
	if strings.TrimSpace(target) == "" {
		return render.PrimeHint{}, false
	}
	startDir := hintStartDir(target, workDir)
	rc := resolveHookCorpus(startDir, projectRoot, cache)
	if !rc.ok {
		return render.PrimeHint{}, false
	}
	return matchHintFrom(target, rc.cfg, projectRoot, workDir, rc.normConfigDir)
}

func matchHookHintCommand(command, projectRoot string) (render.PrimeHint, bool) {
	if strings.TrimSpace(command) == "" {
		return render.PrimeHint{}, false
	}
	segments := splitShellSegments(command)
	workDir := projectRoot
	loopVars := make(map[string][]string)
	cache := make(map[string]resolvedHookCorpus)

	var best render.PrimeHint
	matched := false

	for _, seg := range segments {
		words, readRedirects := stripRedirectionsAndPrefixes(seg)
		if len(words) == 0 {
			continue
		}
		if words[0] == "for" && len(words) >= 4 && words[2] == "in" {
			varName := words[1]
			items := slices.Clone(words[3:])
			loopVars["$"+varName] = items
			loopVars["${"+varName+"}"] = items
			continue
		}
		if words[0] == "cd" {
			workDir = stepWorkDir(workDir, projectRoot, words[1:])
			continue
		}

		cmdName := filepath.Base(words[0])
		category := classifyShellInspectCmd(cmdName)
		if category == shellCmdNone {
			continue
		}

		candidates := extractInspectPaths(cmdName, words[1:], readRedirects)
		if len(candidates) == 0 && category == shellCmdList && normalizeDir(workDir) != normalizeDir(projectRoot) {
			candidates = []string{workDir}
		}
		if len(candidates) == 0 {
			continue
		}
		expanded := expandLoopVars(candidates, loopVars)
		for _, cand := range expanded {
			startDir := hintStartDir(cand, workDir)
			rc := resolveHookCorpus(startDir, projectRoot, cache)
			if !rc.ok {
				continue
			}
			ph, ok := matchHintFrom(cand, rc.cfg, projectRoot, workDir, rc.normConfigDir)
			if !ok {
				continue
			}
			tailored := buildCommandPrimeHint(rc.cfg, category, cmdName, ph.Kind, ph.Path)
			if !matched || (best.Kind != "file" && tailored.Kind == "file") {
				best = tailored
				matched = true
			}
		}
	}
	return best, matched
}

func resolveHookCorpus(startDir, projectRoot string, cache map[string]resolvedHookCorpus) resolvedHookCorpus {
	key := normalizeDir(startDir)
	if cache != nil {
		if cached, ok := cache[key]; ok {
			return cached
		}
	}
	stopRoot := findStopRoot(projectRoot)
	cfgPath := findNearestConfig(startDir, stopRoot)

	var res resolvedHookCorpus
	if cfgPath != "" {
		cfgDir := filepath.Dir(cfgPath)
		cfg, err := config.Resolve(config.Options{Root: cfgDir, ConfigPath: cfgPath})
		if err == nil {
			res = resolvedHookCorpus{
				ok:            true,
				cfg:           cfg,
				normConfigDir: normalizeDir(cfgDir),
			}
		}
	} else {
		cfg, err := config.Resolve(config.Options{Root: projectRoot})
		if err == nil {
			res = resolvedHookCorpus{
				ok:  true,
				cfg: cfg,
			}
		}
	}
	if cache != nil {
		cache[key] = res
	}
	return res
}

func hintStartDir(target, workDir string) string {
	if strings.ContainsAny(target, "*?[") {
		if staticDir, ok := globStaticDir(target); ok {
			return resolveAbsPath(workDir, staticDir)
		}
		return workDir
	}
	abs := resolveAbsPath(workDir, target)
	if strings.HasSuffix(target, "/") || strings.HasSuffix(target, "\\") {
		return abs
	}
	if info, err := os.Stat(abs); err == nil && info.IsDir() {
		return abs
	}
	return filepath.Dir(abs)
}

// findStopRoot returns the enclosing git repository root for projectRoot when
// one exists, or projectRoot itself otherwise, so walking up for docdag.yaml
// never escapes the repository.
func findStopRoot(projectRoot string) string {
	norm := normalizeDir(projectRoot)
	cur := norm
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return norm
		}
		cur = parent
	}
}

// findNearestConfig walks up from startDir toward stopRoot (inclusive) looking
// for docdag.yaml. Paths outside stopRoot return "".
func findNearestConfig(startDir, stopRoot string) string {
	normStart := normalizeDir(startDir)
	normStop := normalizeDir(stopRoot)
	if normStart != normStop && !isProperSubdir(normStart, normStop) {
		return ""
	}
	cur := normStart
	for {
		candidate := filepath.Join(cur, config.DefaultConfigFile)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
		if cur == normStop {
			return ""
		}
		// Stop at a nested repository boundary (e.g. submodule) after checking its root.
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return ""
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

// hasCorpusCandidate reports whether root holds docdag.yaml or an on-disk
// case-matching well-known directory. Unlike config.Discover, an empty
// well-known directory returns true so SessionStart surfaces the fail-closed
// empty-corpus diagnostic (ADR-0007 / ADR-0010).
func hasCorpusCandidate(root string) bool {
	if info, err := os.Stat(filepath.Join(root, config.DefaultConfigFile)); err == nil && !info.IsDir() {
		return true
	}
	for _, candidate := range config.DiscoveryPaths() {
		dir := filepath.Join(root, filepath.FromSlash(candidate))
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			if matchesDirOnDiskCase(root, candidate) {
				return true
			}
		}
	}
	return false
}

func matchesDirOnDiskCase(root, candidate string) bool {
	parent := root
	for component := range strings.SplitSeq(candidate, "/") {
		if component == "" || component == "." {
			continue
		}
		entries, err := os.ReadDir(parent)
		if err != nil {
			return false
		}
		if !slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == component }) {
			return false
		}
		parent = filepath.Join(parent, component)
	}
	return true
}

func resolveClaudeRoot(payloadCwd string) string {
	root := strings.TrimSpace(os.Getenv(envClaudeProjectDir))
	if root == "" {
		root = strings.TrimSpace(payloadCwd)
	}
	if root == "" {
		wd, err := os.Getwd()
		if err != nil {
			return ""
		}
		root = wd
	}
	return existingAbsDir(root)
}

func resolveAgyRoot(cwd string, workspacePaths []string) string {
	root := strings.TrimSpace(cwd)
	if root == "" && len(workspacePaths) > 0 {
		root = strings.TrimSpace(workspacePaths[0])
	}
	if root == "" {
		return ""
	}
	return existingAbsDir(root)
}

func existingAbsDir(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	if !isExistingDir(abs) {
		return ""
	}
	return abs
}

func isExistingDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func resolveAbsPath(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(base, p))
}

func globTarget(dirPath, pattern string) string {
	switch {
	case dirPath != "" && pattern != "":
		if filepath.IsAbs(pattern) || strings.HasPrefix(pattern, "/") {
			return pattern
		}
		return strings.TrimRight(dirPath, "/\\") + "/" + pattern
	case pattern != "":
		return pattern
	default:
		return dirPath
	}
}

func firstStringField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if raw, ok := m[k]; ok {
			if s, ok := raw.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

func sanitizeHookID(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func hookStateDir(defaultSubdir string) string {
	if dir := strings.TrimSpace(os.Getenv(envPluginData)); dir != "" {
		return dir
	}
	return filepath.Join(os.TempDir(), defaultSubdir)
}

func claudeHintedPath(sessionID string) string {
	return filepath.Join(hookStateDir(claudeHookStateSubdir), sessionID+".hinted")
}

func recordHintIfNew(hintedFile, key string) bool {
	if err := os.MkdirAll(filepath.Dir(hintedFile), 0o700); err != nil {
		return true
	}
	if f, err := os.Open(hintedFile); err == nil {
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			if strings.TrimRight(scanner.Text(), "\r") == key {
				_ = f.Close()
				return false
			}
		}
		_ = f.Close()
	}
	f, err := os.OpenFile(hintedFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return true
	}
	_, _ = fmt.Fprintln(f, key)
	_ = f.Close()
	return true
}

func appendPending(pendingFile, msg string) {
	f, err := os.OpenFile(pendingFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(f, strings.TrimRight(msg, "\r\n"))
	_ = f.Close()
}

func drainPending(pendingFile string) string {
	claimed := fmt.Sprintf("%s.%d.%d", pendingFile, os.Getpid(), time.Now().UnixNano())
	if err := os.Rename(pendingFile, claimed); err != nil {
		return ""
	}
	defer func() { _ = os.Remove(claimed) }()
	data, err := os.ReadFile(claimed)
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(data), "\r\n")
}

func decodeStdinJSON(r io.Reader, dst any) bool {
	if r == nil {
		return false
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return false
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return false
	}
	return json.Unmarshal(data, dst) == nil
}

func writeAgyInject(w io.Writer, msg string) error {
	return writeHookJSON(w, agyInjectResponse{
		InjectSteps: []agyInjectStep{
			{SystemMessage: agySystemMessage{SystemMessage: msg}},
		},
	})
}

func writeHookJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return strings.TrimRight(line, "\r")
}

package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runWithInput(t *testing.T, stdin string, args ...string) runResult {
	t.Helper()
	var out, errOut bytes.Buffer
	code := executeWithInput(args, strings.NewReader(stdin), &out, &errOut)
	return runResult{code: code, stdout: out.String(), stderr: errOut.String()}
}

func mustMarshalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal JSON: %v", err)
	}
	return string(b)
}

type claudePreResp struct {
	HookSpecificOutput struct {
		HookEventName            string `json:"hookEventName"`
		AdditionalContext        string `json:"additionalContext"`
		PermissionDecision       string `json:"permissionDecision"`
		PermissionDecisionReason string `json:"permissionDecisionReason"`
	} `json:"hookSpecificOutput"`
}

type agyInjectResp struct {
	InjectSteps []struct {
		SystemMessage struct {
			SystemMessage string `json:"systemMessage"`
		} `json:"systemMessage"`
	} `json:"injectSteps"`
}

func TestHookHelpAndSubcommands(t *testing.T) {
	t.Run("root help lists hook", func(t *testing.T) {
		got := run(t, "--help")
		assertExit(t, got, 0)
		if !strings.Contains(got.stdout, "\n  hook ") {
			t.Errorf("root --help missing hook command:\n%s", got.stdout)
		}
	})

	t.Run("hook help lists claude and agy", func(t *testing.T) {
		got := run(t, "hook", "--help")
		assertExit(t, got, 0)
		for _, want := range []string{"claude", "agy"} {
			if !strings.Contains(got.stdout, want) {
				t.Errorf("hook --help missing %q:\n%s", want, got.stdout)
			}
		}
	})

	t.Run("unknown hook target exits 2", func(t *testing.T) {
		got := run(t, "hook", "unknown")
		assertExit(t, got, 2)
	})
}

func TestHookClaudeSessionStart(t *testing.T) {
	t.Run("silent without a corpus", func(t *testing.T) {
		project := t.TempDir()
		t.Setenv(envClaudeProjectDir, project)

		got := runWithInput(t, "", "hook", "claude", "session-start")
		assertExit(t, got, 0)
		if got.stdout != "" || got.stderr != "" {
			t.Errorf("got stdout=%q stderr=%q, want silence", got.stdout, got.stderr)
		}
	})

	t.Run("passing corpus prints prime brief", func(t *testing.T) {
		project := writeDocs(t, map[string]string{
			"docs/adr/0001-first.md": "---\ntitle: First\nstatus: accepted\ndate: 2025-01-01\n---\n\n# First\n",
		})
		t.Setenv(envClaudeProjectDir, project)

		got := runWithInput(t, "", "hook", "claude", "session-start")
		assertExit(t, got, 0)
		if got.stderr != "" {
			t.Errorf("stderr = %q, want empty", got.stderr)
		}
		ls := lines(got.stdout)
		if len(ls) < 3 || ls[0] != "docdag validate: OK: 1 docs, 0 typed edges, no cycles" {
			t.Fatalf("stdout lines = %q, want prime brief starting with OK summary", ls)
		}
		if !strings.Contains(got.stdout, "docdag context") {
			t.Errorf("stdout missing docdag context guidance: %q", got.stdout)
		}
	})

	t.Run("failing corpus prints FAILED header and exits 0", func(t *testing.T) {
		project := writeDocs(t, map[string]string{
			"docs/adr/0001-first.md":  "---\ntitle: First\nstatus: accepted\ndate: 2025-01-01\n---\n\n# First\n",
			"docs/adr/0002-second.md": "---\ntitle: Second\nstatus: accepted\nsupersedes:\n  - 0001\ndate: 2025-01-02\n---\n\n# Second\n",
		})
		t.Setenv(envClaudeProjectDir, "")
		t.Chdir(project)

		got := runWithInput(t, "", "hook", "claude", "session-start")
		assertExit(t, got, 0)
		ls := lines(got.stdout)
		if len(ls) < 3 || ls[0] != "docdag validate: FAILED: 1 error" || ls[1] != "run docdag validate to see the findings" {
			t.Fatalf("stdout lines = %q, want FAILED summary + follow-up", ls)
		}
	})

	t.Run("empty well-known dir prints exited 3 diagnostic and exits 0", func(t *testing.T) {
		project := t.TempDir()
		if err := os.MkdirAll(filepath.Join(project, "docs", "adr"), 0o750); err != nil {
			t.Fatal(err)
		}
		t.Setenv(envClaudeProjectDir, project)

		got := runWithInput(t, "", "hook", "claude", "session-start")
		assertExit(t, got, 0)
		ls := lines(got.stdout)
		if len(ls) != 1 || !strings.HasPrefix(ls[0], "docdag validate: exited 3: ") {
			t.Errorf("stdout lines = %q, want one 'docdag validate: exited 3: ...' line", ls)
		}
	})

	t.Run("invalid docdag.yaml prints exited 3 diagnostic and exits 0", func(t *testing.T) {
		project := writeDocs(t, map[string]string{
			"docdag.yaml": "unknown_key: true\n",
		})
		t.Setenv(envClaudeProjectDir, project)

		got := runWithInput(t, "", "hook", "claude", "session-start")
		assertExit(t, got, 0)
		ls := lines(got.stdout)
		if len(ls) != 1 || !strings.HasPrefix(ls[0], "docdag validate: exited 3: ") {
			t.Errorf("stdout lines = %q, want one 'docdag validate: exited 3: ...' line", ls)
		}
	})
}

func TestHookClaudePreToolUse(t *testing.T) {
	project := writeDocs(t, map[string]string{
		"docs/adr/0001-first.md":  "---\ntitle: First\nstatus: accepted\ndate: 2025-01-01\n---\n\n# First\n",
		"docs/adr/0002-second.md": "---\ntitle: Second\nstatus: accepted\ndate: 2025-01-02\n---\n\n# Second\n",
		"docs/adr/README.md":      "# ADRs\n",
		"README.md":               "# Root\n",
	})
	t.Setenv(envClaudeProjectDir, project)
	t.Setenv(envHookStrict, "")

	t.Run("Read Glob Grep Bash advise without blocking", func(t *testing.T) {
		t.Setenv(envPluginData, t.TempDir())
		doc1 := filepath.Join(project, "docs", "adr", "0001-first.md")

		readGot := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Read",
			"tool_input": map[string]any{"file_path": doc1},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, readGot, 0)
		if strings.Contains(readGot.stdout, "permissionDecision") {
			t.Errorf("Read emitted permissionDecision: %q", readGot.stdout)
		}
		resp := decodeJSON[claudePreResp](t, readGot.stdout)
		if resp.HookSpecificOutput.HookEventName != "PreToolUse" {
			t.Errorf("hookEventName = %q, want PreToolUse", resp.HookSpecificOutput.HookEventName)
		}
		if !strings.Contains(resp.HookSpecificOutput.AdditionalContext, "docdag context docs/adr/0001-first.md") {
			t.Errorf("additionalContext = %q, want docdag context docs/adr/0001-first.md", resp.HookSpecificOutput.AdditionalContext)
		}

		globGot := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Glob",
			"tool_input": map[string]any{"path": "docs/adr", "pattern": "*.md"},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, globGot, 0)
		if !strings.Contains(globGot.stdout, "docdag query --binding") {
			t.Errorf("Glob stdout = %q, want docdag query --binding", globGot.stdout)
		}

		grepGot := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Grep",
			"tool_input": map[string]any{"glob": "docs/adr/*.md"},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, grepGot, 0)
		if !strings.Contains(grepGot.stdout, "docdag query --binding") {
			t.Errorf("Grep stdout = %q, want docdag query --binding", grepGot.stdout)
		}

		bashGot := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Bash",
			"tool_input": map[string]any{"command": "grep foo docs/adr/0001-first.md"},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, bashGot, 0)
		if strings.Contains(bashGot.stdout, "permissionDecision") {
			t.Errorf("non-strict Bash emitted permissionDecision: %q", bashGot.stdout)
		}
		bashResp := decodeJSON[claudePreResp](t, bashGot.stdout)
		if !strings.Contains(bashResp.HookSpecificOutput.AdditionalContext, "--section Consequences") {
			t.Errorf("Bash additionalContext = %q, want --section Consequences", bashResp.HookSpecificOutput.AdditionalContext)
		}
	})

	t.Run("unmanaged exempt and safe inputs stay silent", func(t *testing.T) {
		t.Setenv(envPluginData, t.TempDir())
		for _, payload := range []string{
			"",
			"{not json",
			mustMarshalJSON(t, map[string]any{"tool_name": "Read", "tool_input": map[string]any{"file_path": filepath.Join(project, "README.md")}}),
			mustMarshalJSON(t, map[string]any{"tool_name": "Read", "tool_input": map[string]any{"file_path": filepath.Join(project, "docs", "adr", "README.md")}}),
			mustMarshalJSON(t, map[string]any{"tool_name": "Grep", "tool_input": map[string]any{"pattern": "foo"}}),
			mustMarshalJSON(t, map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "docdag context docs/adr/0001-first.md"}}),
			mustMarshalJSON(t, map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "git diff docs/adr/0001-first.md"}}),
			mustMarshalJSON(t, map[string]any{"tool_name": "Edit", "tool_input": map[string]any{"file_path": "docs/adr/0001-first.md"}}),
		} {
			got := runWithInput(t, payload, "hook", "claude", "pre-tool-use")
			assertExit(t, got, 0)
			if got.stdout != "" || got.stderr != "" {
				t.Errorf("payload %s produced stdout=%q stderr=%q, want silence", payload, got.stdout, got.stderr)
			}
		}
	})

	t.Run("deduplicates per session_id and target", func(t *testing.T) {
		stateDir := t.TempDir()
		t.Setenv(envPluginData, stateDir)
		doc1Abs := filepath.Join(project, "docs", "adr", "0001-first.md")
		doc2Abs := filepath.Join(project, "docs", "adr", "0002-second.md")

		first := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"session_id": "sess-1",
			"tool_name":  "Read",
			"tool_input": map[string]any{"file_path": doc1Abs},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, first, 0)
		if first.stdout == "" {
			t.Fatal("first Read produced no hint")
		}

		// Repeat Read with relative spelling of the same file must be deduplicated.
		repeat := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"session_id": "sess-1",
			"tool_name":  "Read",
			"tool_input": map[string]any{"file_path": "docs/adr/0001-first.md"},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, repeat, 0)
		if repeat.stdout != "" {
			t.Errorf("repeat Read produced %q, want silence (deduplicated)", repeat.stdout)
		}

		// Different file in same session still hints.
		second := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"session_id": "sess-1",
			"tool_name":  "Read",
			"tool_input": map[string]any{"file_path": doc2Abs},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, second, 0)
		if !strings.Contains(second.stdout, "0002-second.md") {
			t.Errorf("second file Read = %q, want hint for 0002-second.md", second.stdout)
		}

		// Bash grep on doc1 uses a separate cmd:grep: key so it hints once, then dedupes.
		grep1 := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"session_id": "sess-1",
			"tool_name":  "Bash",
			"tool_input": map[string]any{"command": "grep alpha docs/adr/0001-first.md"},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, grep1, 0)
		if grep1.stdout == "" {
			t.Fatal("first Bash grep produced no hint")
		}
		grep2 := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"session_id": "sess-1",
			"tool_name":  "Bash",
			"tool_input": map[string]any{"command": "grep beta docs/adr/0001-first.md"},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, grep2, 0)
		if grep2.stdout != "" {
			t.Errorf("second Bash grep produced %q, want silence (deduplicated)", grep2.stdout)
		}

		// A different session_id still receives the hint for doc1.
		otherSession := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"session_id": "sess-2",
			"tool_name":  "Read",
			"tool_input": map[string]any{"file_path": doc1Abs},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, otherSession, 0)
		if otherSession.stdout == "" {
			t.Errorf("different session_id produced silence, want hint")
		}
	})

	t.Run("deduplicates under os.TempDir when PLUGIN_DATA is unset", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv(envPluginData, "")
		t.Setenv("TMPDIR", tmp)
		t.Setenv("TEMP", tmp)
		t.Setenv("TMP", tmp)

		payload := mustMarshalJSON(t, map[string]any{
			"session_id": "tmp-sess-1",
			"tool_name":  "Read",
			"tool_input": map[string]any{"file_path": "docs/adr/0001-first.md"},
		})
		first := runWithInput(t, payload, "hook", "claude", "pre-tool-use")
		assertExit(t, first, 0)
		if first.stdout == "" {
			t.Fatal("first Read with TMPDIR fallback produced no hint")
		}
		second := runWithInput(t, payload, "hook", "claude", "pre-tool-use")
		assertExit(t, second, 0)
		if second.stdout != "" {
			t.Errorf("second Read with TMPDIR fallback = %q, want silence", second.stdout)
		}
	})

	t.Run("strict mode denies Bash repeatedly without dedupe while keeping Read advisory", func(t *testing.T) {
		t.Setenv(envPluginData, t.TempDir())
		t.Setenv(envHookStrict, "1")

		bashPayload := mustMarshalJSON(t, map[string]any{
			"session_id": "strict-sess",
			"tool_name":  "Bash",
			"tool_input": map[string]any{"command": "sed -n '1,20p' docs/adr/0001-first.md"},
		})
		for attempt := 1; attempt <= 2; attempt++ {
			got := runWithInput(t, bashPayload, "hook", "claude", "pre-tool-use")
			assertExit(t, got, 0)
			resp := decodeJSON[claudePreResp](t, got.stdout)
			if resp.HookSpecificOutput.PermissionDecision != "deny" {
				t.Fatalf("attempt %d: permissionDecision = %q, want deny (stdout=%q)", attempt, resp.HookSpecificOutput.PermissionDecision, got.stdout)
			}
			if !strings.Contains(resp.HookSpecificOutput.PermissionDecisionReason, "docdag query --binding") {
				t.Errorf("attempt %d: permissionDecisionReason = %q, want docdag query guidance", attempt, resp.HookSpecificOutput.PermissionDecisionReason)
			}
			if strings.Contains(got.stdout, "additionalContext") {
				t.Errorf("attempt %d: strict deny must omit additionalContext: %q", attempt, got.stdout)
			}
		}

		readGot := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"session_id": "strict-sess",
			"tool_name":  "Read",
			"tool_input": map[string]any{"file_path": filepath.Join(project, "docs", "adr", "0001-first.md")},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, readGot, 0)
		if strings.Contains(readGot.stdout, "permissionDecision") {
			t.Errorf("Read under strict mode emitted permissionDecision: %q", readGot.stdout)
		}
		if !strings.Contains(readGot.stdout, "docdag context") {
			t.Errorf("Read under strict mode = %q, want advisory hint", readGot.stdout)
		}
	})
}

func TestHookClaudePostToolUse(t *testing.T) {
	t.Run("bare relative docdag.yaml runs lint", func(t *testing.T) {
		tautological := `preset: adr
rules:
  - name: everything
    severity: warn
    when: {}
    message: fires on every document
`
		project := writeDocs(t, map[string]string{
			"docdag.yaml":            tautological,
			"docs/adr/0001-first.md": "---\ntitle: First\nstatus: accepted\ndate: 2025-01-01\n---\n\n# First\n",
		})
		t.Setenv(envClaudeProjectDir, project)

		got := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Edit",
			"tool_input": map[string]any{"file_path": "docdag.yaml"},
		}), "hook", "claude", "post-tool-use")
		assertExit(t, got, 2)
		if got.stdout != "" {
			t.Errorf("stdout = %q, want empty", got.stdout)
		}
		if !strings.Contains(got.stderr, "WARN tautological_rule") {
			t.Errorf("stderr = %q, want tautological_rule lint finding", got.stderr)
		}
	})

	t.Run("clean bare docdag.yaml exits 0 silently", func(t *testing.T) {
		project := writeDocs(t, map[string]string{
			"docdag.yaml":            "preset: adr\n",
			"docs/adr/0001-first.md": "---\ntitle: First\nstatus: accepted\ndate: 2025-01-01\n---\n\n# First\n",
		})
		t.Setenv(envClaudeProjectDir, project)

		got := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Edit",
			"tool_input": map[string]any{"file_path": "docdag.yaml"},
		}), "hook", "claude", "post-tool-use")
		assertExit(t, got, 0)
		if got.stdout != "" || got.stderr != "" {
			t.Errorf("got stdout=%q stderr=%q, want silence", got.stdout, got.stderr)
		}
	})

	t.Run("unreadable docdag.yaml fails closed with exit 2", func(t *testing.T) {
		project := writeDocs(t, map[string]string{
			"docdag.yaml": "edges: 3\n",
		})
		t.Setenv(envClaudeProjectDir, project)

		got := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Edit",
			"tool_input": map[string]any{"file_path": "docdag.yaml"},
		}), "hook", "claude", "post-tool-use")
		assertExit(t, got, 2)
		if got.stdout != "" {
			t.Errorf("stdout = %q, want empty", got.stdout)
		}
		if got.stderr == "" {
			t.Error("stderr is empty, want decode error")
		}
	})

	t.Run("managed markdown validation blocks only when touching edited file", func(t *testing.T) {
		project := writeDocs(t, map[string]string{
			"docs/adr/0001-clean.md": "---\ntitle: Clean\nstatus: accepted\ndate: 2025-01-01\n---\n\n# Clean\n",
			"docs/adr/0002-bad.md":   "---\ntitle: Bad\nstatus: accepted\nsupersedes:\n  - 0099\ndate: 2025-01-02\n---\n\n# Bad\n",
			"README.md":              "# Root\n",
		})
		t.Setenv(envClaudeProjectDir, project)

		bad := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Edit",
			"tool_input": map[string]any{"file_path": filepath.Join(project, "docs", "adr", "0002-bad.md")},
		}), "hook", "claude", "post-tool-use")
		assertExit(t, bad, 2)
		if bad.stdout != "" || !strings.Contains(bad.stderr, "ERROR dangling_ref") {
			t.Errorf("bad doc: stdout=%q stderr=%q, want dangling_ref on stderr", bad.stdout, bad.stderr)
		}

		clean := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Edit",
			"tool_input": map[string]any{"file_path": filepath.Join(project, "docs", "adr", "0001-clean.md")},
		}), "hook", "claude", "post-tool-use")
		assertExit(t, clean, 0)
		if clean.stdout != "" || clean.stderr != "" {
			t.Errorf("clean doc: stdout=%q stderr=%q, want silence", clean.stdout, clean.stderr)
		}

		unrelated := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Write",
			"tool_input": map[string]any{"file_path": filepath.Join(project, "README.md")},
		}), "hook", "claude", "post-tool-use")
		assertExit(t, unrelated, 0)
		if unrelated.stdout != "" || unrelated.stderr != "" {
			t.Errorf("unrelated doc: stdout=%q stderr=%q, want silence", unrelated.stdout, unrelated.stderr)
		}
	})
}

func TestHookNestedCorpusDiscovery(t *testing.T) {
	// Outer directory contains a decoy docdag.yaml above the repo root to prove
	// config walk-up stops at the repository (.git) boundary.
	outer := writeDocs(t, map[string]string{
		"docdag.yaml":                           "unknown_decoy_key: true\n",
		"repo/.git/HEAD":                        "ref: refs/heads/main\n",
		"repo/README.md":                        "# Monorepo\n",
		"repo/services/x/docdag.yaml":           "dir: decisions\n",
		"repo/services/x/README.md":             "# Service X\n",
		"repo/services/x/decisions/0001-ok.md":  "---\ntitle: OK\nstatus: accepted\ndate: 2025-01-01\n---\n\n# OK\n",
		"repo/services/x/decisions/0002-bad.md": "---\ntitle: Bad\nstatus: accepted\nsupersedes:\n  - 0099\ndate: 2025-01-02\n---\n\n# Bad\n",
		"repo/services/y/docdag.yaml":           "preset: adr\n",
		"repo/services/y/docs/adr/0001-y.md":    "---\ntitle: Y\nstatus: accepted\nsupersedes:\n  - 0088\ndate: 2025-01-03\n---\n\n# Y\n",
	})
	repo := filepath.Join(outer, "repo")
	t.Setenv(envClaudeProjectDir, repo)
	t.Setenv(envHookStrict, "")

	t.Run("stops at repo root and ignores decoy outer docdag.yaml", func(t *testing.T) {
		got := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Edit",
			"tool_input": map[string]any{"file_path": filepath.Join(repo, "README.md")},
		}), "hook", "claude", "post-tool-use")
		assertExit(t, got, 0)
		if got.stdout != "" || got.stderr != "" {
			t.Errorf("got stdout=%q stderr=%q, want silence (must not read outer decoy config)", got.stdout, got.stderr)
		}
	})

	t.Run("validates edited doc in nested explicit-dir corpus", func(t *testing.T) {
		got := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Edit",
			"tool_input": map[string]any{"file_path": filepath.Join(repo, "services", "x", "decisions", "0002-bad.md")},
		}), "hook", "claude", "post-tool-use")
		assertExit(t, got, 2)
		if !strings.Contains(got.stderr, "ERROR dangling_ref") {
			t.Errorf("stderr = %q, want dangling_ref from services/x corpus", got.stderr)
		}

		unmanaged := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Edit",
			"tool_input": map[string]any{"file_path": filepath.Join(repo, "services", "x", "README.md")},
		}), "hook", "claude", "post-tool-use")
		assertExit(t, unmanaged, 0)
		if unmanaged.stdout != "" || unmanaged.stderr != "" {
			t.Errorf("nested README got stdout=%q stderr=%q, want silence", unmanaged.stdout, unmanaged.stderr)
		}
	})

	t.Run("validates edited doc in nested discovered-dir corpus", func(t *testing.T) {
		got := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Edit",
			"tool_input": map[string]any{"file_path": "services/y/docs/adr/0001-y.md"},
		}), "hook", "claude", "post-tool-use")
		assertExit(t, got, 2)
		if !strings.Contains(got.stderr, "ERROR dangling_ref") {
			t.Errorf("stderr = %q, want dangling_ref from services/y corpus", got.stderr)
		}
	})

	t.Run("hints on nested Read Glob and Bash commands", func(t *testing.T) {
		t.Setenv(envPluginData, t.TempDir())

		readGot := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"session_id": "nested-sess",
			"tool_name":  "Read",
			"tool_input": map[string]any{"file_path": "services/x/decisions/0001-ok.md"},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, readGot, 0)
		resp := decodeJSON[claudePreResp](t, readGot.stdout)
		if !strings.Contains(resp.HookSpecificOutput.AdditionalContext, "services/x/decisions/0001-ok.md") {
			t.Errorf("nested Read hint = %q, want nested path", resp.HookSpecificOutput.AdditionalContext)
		}

		globGot := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"session_id": "nested-sess",
			"tool_name":  "Glob",
			"tool_input": map[string]any{"path": "services/x/decisions", "pattern": "*.md"},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, globGot, 0)
		if !strings.Contains(globGot.stdout, "docdag query --binding") {
			t.Errorf("nested Glob hint = %q, want docdag query --binding", globGot.stdout)
		}

		bashGot := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"session_id": "nested-sess",
			"tool_name":  "Bash",
			"tool_input": map[string]any{"command": "cd services/x && grep foo decisions/0001-ok.md"},
		}), "hook", "claude", "pre-tool-use")
		assertExit(t, bashGot, 0)
		if !strings.Contains(bashGot.stdout, "docdag context services/x/decisions/0001-ok.md") {
			t.Errorf("nested Bash hint = %q, want docdag context services/x/decisions/0001-ok.md", bashGot.stdout)
		}
	})

	t.Run("agy queues validation and read hints for nested corpus", func(t *testing.T) {
		t.Setenv(envPluginData, t.TempDir())

		editOut := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"conversationId": "conv-nested",
			"cwd":            repo,
			"toolCall": map[string]any{
				"name": "edit_file",
				"args": map[string]any{"Path": "services/x/decisions/0002-bad.md"},
			},
		}), "hook", "agy", "post-tool-use")
		assertExit(t, editOut, 0)
		if strings.TrimSpace(editOut.stdout) != "{}" {
			t.Fatalf("agy post-tool-use stdout = %q, want {}", editOut.stdout)
		}

		readOut := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"conversationId": "conv-nested",
			"cwd":            repo,
			"toolCall": map[string]any{
				"name": "read_file",
				"args": map[string]any{"Path": "services/x/decisions/0001-ok.md"},
			},
		}), "hook", "agy", "post-tool-use")
		assertExit(t, readOut, 0)
		if strings.TrimSpace(readOut.stdout) != "{}" {
			t.Fatalf("agy post-tool-use stdout = %q, want {}", readOut.stdout)
		}

		drain := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"conversationId": "conv-nested",
		}), "hook", "agy", "post-invocation")
		assertExit(t, drain, 0)
		resp := decodeJSON[agyInjectResp](t, drain.stdout)
		if len(resp.InjectSteps) != 1 {
			t.Fatalf("injectSteps = %+v, want 1", resp.InjectSteps)
		}
		msg := resp.InjectSteps[0].SystemMessage.SystemMessage
		if !strings.Contains(msg, "ERROR dangling_ref") || !strings.Contains(msg, "docdag context services/x/decisions/0001-ok.md") {
			t.Errorf("drained systemMessage = %q, want both edit finding and read hint", msg)
		}
	})

	t.Run("lints edited nested docdag.yaml independently of root docdag.yaml", func(t *testing.T) {
		tautological := `preset: adr
rules:
  - name: everything
    severity: warn
    when: {}
    message: fires on every document
`
		mono := writeDocs(t, map[string]string{
			"docdag.yaml":                        tautological,
			"docs/adr/0001-root.md":              "---\ntitle: Root\nstatus: accepted\ndate: 2025-01-01\n---\n\n# Root\n",
			"services/clean/docdag.yaml":         "preset: adr\n",
			"services/clean/docs/adr/0001-ok.md": "---\ntitle: Clean\nstatus: accepted\ndate: 2025-01-01\n---\n\n# Clean\n",
			"services/warn/docdag.yaml":          tautological,
			"services/warn/docs/adr/0001-w.md":   "---\ntitle: Warn\nstatus: accepted\ndate: 2025-01-01\n---\n\n# Warn\n",
		})
		t.Setenv(envClaudeProjectDir, mono)

		cleanGot := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Edit",
			"tool_input": map[string]any{"file_path": "services/clean/docdag.yaml"},
		}), "hook", "claude", "post-tool-use")
		assertExit(t, cleanGot, 0)
		if cleanGot.stdout != "" || cleanGot.stderr != "" {
			t.Errorf("clean nested docdag.yaml: stdout=%q stderr=%q, want silence", cleanGot.stdout, cleanGot.stderr)
		}

		warnGot := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"tool_name":  "Edit",
			"tool_input": map[string]any{"file_path": "services/warn/docdag.yaml"},
		}), "hook", "claude", "post-tool-use")
		assertExit(t, warnGot, 2)
		if !strings.Contains(warnGot.stderr, "WARN tautological_rule") {
			t.Errorf("warn nested docdag.yaml stderr = %q, want tautological_rule", warnGot.stderr)
		}
	})
}

func TestHookAgySessionStart(t *testing.T) {
	t.Run("no corpus or empty payload outputs empty JSON", func(t *testing.T) {
		emptyProject := t.TempDir()
		for _, payload := range []string{
			"",
			"{bad json",
			`{}`,
			mustMarshalJSON(t, map[string]any{"cwd": emptyProject}),
		} {
			got := runWithInput(t, payload, "hook", "agy", "session-start")
			assertExit(t, got, 0)
			if strings.TrimSpace(got.stdout) != "{}" || got.stderr != "" {
				t.Errorf("payload %s: stdout=%q stderr=%q, want {}", payload, got.stdout, got.stderr)
			}
		}
	})

	t.Run("injects prime brief using workspacePaths fallback", func(t *testing.T) {
		project := writeDocs(t, map[string]string{
			"docs/adr/0001-first.md": "---\ntitle: First\nstatus: accepted\ndate: 2025-01-01\n---\n\n# First\n",
		})
		got := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"workspacePaths": []string{project},
		}), "hook", "agy", "session-start")
		assertExit(t, got, 0)
		resp := decodeJSON[agyInjectResp](t, got.stdout)
		if len(resp.InjectSteps) != 1 {
			t.Fatalf("injectSteps = %+v, want 1", resp.InjectSteps)
		}
		msg := resp.InjectSteps[0].SystemMessage.SystemMessage
		if !strings.Contains(msg, "docdag validate: OK: 1 docs") || !strings.Contains(msg, "docdag context") {
			t.Errorf("systemMessage = %q, want prime brief", msg)
		}
	})

	t.Run("empty well-known dir injects exited 3 message as JSON", func(t *testing.T) {
		project := t.TempDir()
		if err := os.MkdirAll(filepath.Join(project, "docs", "adr"), 0o750); err != nil {
			t.Fatal(err)
		}
		got := runWithInput(t, mustMarshalJSON(t, map[string]any{"cwd": project}), "hook", "agy", "session-start")
		assertExit(t, got, 0)
		resp := decodeJSON[agyInjectResp](t, got.stdout)
		if len(resp.InjectSteps) != 1 || !strings.HasPrefix(resp.InjectSteps[0].SystemMessage.SystemMessage, "docdag validate: exited 3: ") {
			t.Errorf("response = %q, want exited 3 systemMessage", got.stdout)
		}
	})
}

func TestHookAgyPostToolAndPostInvocation(t *testing.T) {
	tautological := `preset: adr
rules:
  - name: everything
    severity: warn
    when: {}
    message: fires on every document
`
	project := writeDocs(t, map[string]string{
		"docdag.yaml":            tautological,
		"docs/adr/0001-first.md": "---\ntitle: First\nstatus: accepted\ndate: 2025-01-01\n---\n\n# First\n",
		"docs/adr/0002-bad.md":   "---\ntitle: Bad\nstatus: accepted\nsupersedes:\n  - 0099\ndate: 2025-01-02\n---\n\n# Bad\n",
	})
	stateDir := t.TempDir()
	t.Setenv(envPluginData, stateDir)

	t.Run("bare docdag.yaml edit queues lint warning and drains once", func(t *testing.T) {
		tool := runWithInput(t, mustMarshalJSON(t, map[string]any{
			"conversationId": "conv-lint",
			"cwd":            project,
			"toolCall": map[string]any{
				"name": "write_file",
				"args": map[string]any{"TargetFile": "docdag.yaml"},
			},
		}), "hook", "agy", "post-tool-use")
		assertExit(t, tool, 0)
		if strings.TrimSpace(tool.stdout) != "{}" {
			t.Fatalf("post-tool-use stdout = %q, want {}", tool.stdout)
		}

		drain1 := runWithInput(t, mustMarshalJSON(t, map[string]any{"conversationId": "conv-lint"}), "hook", "agy", "post-invocation")
		assertExit(t, drain1, 0)
		resp := decodeJSON[agyInjectResp](t, drain1.stdout)
		if len(resp.InjectSteps) != 1 || !strings.Contains(resp.InjectSteps[0].SystemMessage.SystemMessage, "WARN tautological_rule") {
			t.Fatalf("drain1 = %q, want tautological_rule warning", drain1.stdout)
		}

		drain2 := runWithInput(t, mustMarshalJSON(t, map[string]any{"conversationId": "conv-lint"}), "hook", "agy", "post-invocation")
		assertExit(t, drain2, 0)
		if strings.TrimSpace(drain2.stdout) != "{}" {
			t.Errorf("drain2 = %q, want {}", drain2.stdout)
		}
	})

	t.Run("read and run_command hints deduplicate and sanitize conversationId", func(t *testing.T) {
		rawConv := "../conv/read:1"
		readPayload := mustMarshalJSON(t, map[string]any{
			"conversationId": rawConv,
			"workspacePaths": []string{project},
			"toolCall": map[string]any{
				"name": "grep_search",
				"args": map[string]any{"SearchPath": filepath.Join(project, "docs", "adr", "0001-first.md")},
			},
		})
		_ = runWithInput(t, readPayload, "hook", "agy", "post-tool-use")
		drain1 := runWithInput(t, mustMarshalJSON(t, map[string]any{"conversationId": rawConv}), "hook", "agy", "post-invocation")
		assertExit(t, drain1, 0)
		resp1 := decodeJSON[agyInjectResp](t, drain1.stdout)
		if len(resp1.InjectSteps) != 1 || !strings.Contains(resp1.InjectSteps[0].SystemMessage.SystemMessage, "docdag context docs/adr/0001-first.md") {
			t.Fatalf("first read drain = %q, want docdag context docs/adr/0001-first.md", drain1.stdout)
		}

		// Repeat read of the same target must deduplicate.
		_ = runWithInput(t, readPayload, "hook", "agy", "post-tool-use")
		drain2 := runWithInput(t, mustMarshalJSON(t, map[string]any{"conversationId": rawConv}), "hook", "agy", "post-invocation")
		if strings.TrimSpace(drain2.stdout) != "{}" {
			t.Errorf("repeat read drain = %q, want {}", drain2.stdout)
		}

		// Shell command against the same file uses cmd:<tool>:<path> and queues once.
		cmdPayload := mustMarshalJSON(t, map[string]any{
			"conversationId": rawConv,
			"cwd":            project,
			"toolCall": map[string]any{
				"name": "run_command",
				"args": map[string]any{"command": "head -n 20 docs/adr/0001-first.md"},
			},
		})
		_ = runWithInput(t, cmdPayload, "hook", "agy", "post-tool-use")
		drain3 := runWithInput(t, mustMarshalJSON(t, map[string]any{"conversationId": rawConv}), "hook", "agy", "post-invocation")
		resp3 := decodeJSON[agyInjectResp](t, drain3.stdout)
		if len(resp3.InjectSteps) != 1 || !strings.Contains(resp3.InjectSteps[0].SystemMessage.SystemMessage, "docdag stats --fields") {
			t.Fatalf("run_command drain = %q, want docdag stats --fields hint", drain3.stdout)
		}

		_ = runWithInput(t, cmdPayload, "hook", "agy", "post-tool-use")
		drain4 := runWithInput(t, mustMarshalJSON(t, map[string]any{"conversationId": rawConv}), "hook", "agy", "post-invocation")
		if strings.TrimSpace(drain4.stdout) != "{}" {
			t.Errorf("repeat run_command drain = %q, want {}", drain4.stdout)
		}

		// Sanitized state file lives directly inside stateDir, never escaping it.
		if _, err := os.Stat(filepath.Join(stateDir, "convread1.hinted")); err != nil {
			t.Errorf("expected sanitized hinted file in stateDir: %v", err)
		}
	})

	t.Run("post-invocation handles empty and invalid payloads safely", func(t *testing.T) {
		for _, payload := range []string{"", "{bad", `{}`, `{"conversationId":"///"}`} {
			got := runWithInput(t, payload, "hook", "agy", "post-invocation")
			assertExit(t, got, 0)
			if strings.TrimSpace(got.stdout) != "{}" || got.stderr != "" {
				t.Errorf("payload %s: stdout=%q stderr=%q, want {}", payload, got.stdout, got.stderr)
			}
		}
	})
}

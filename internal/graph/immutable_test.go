package graph

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/vcs"
	"github.com/Kaikei-e/DocDag/model"
)

const (
	testAcceptedDoc = "---\ntitle: Serve images from the application\nstatus: accepted\ndate: 2025-01-01\n---\n\n" +
		"# Serve images from the application\n\n## Decision Outcome\n\nThe application resizes and serves images itself.\n"
	testProposedDoc = "---\ntitle: Serve images from a CDN\nstatus: proposed\ndate: 2025-02-01\n---\n\n" +
		"# Serve images from a CDN\n\n## Decision Outcome\n\nA CDN fronts the image endpoint.\n"
	testBodylessDoc = "---\ntitle: Serve images from the application\nstatus: accepted\ndate: 2025-01-01\n---\n"
)

// testImmutableRepo commits an ADR corpus and returns the repository directory
// and an open handle on it.
func testImmutableRepo(t *testing.T, files map[string]string) (string, *vcs.Repo) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	dir := t.TempDir()
	testGit(t, dir, "init", "--quiet")
	testWriteFiles(t, dir, files)
	testCommit(t, dir, "the first revision")
	repo, err := vcs.Open(dir)
	if err != nil {
		t.Fatalf("open repository: %v", err)
	}
	return dir, repo
}

// testCommit records the working tree. Identity comes from flags, so a runner
// without a git identity commits like any other.
func testCommit(t *testing.T, dir, message string) {
	t.Helper()
	testGit(t, dir, "add", "-A")
	testGit(t, dir,
		"-c", "user.name=DocDag Test",
		"-c", "user.email=test@example.test",
		"-c", "commit.gpgsign=false",
		"commit", "--quiet", "-m", message)
}

func testGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+filepath.Join(dir, "nonexistent-gitconfig"), "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func testWriteFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("mkdir for %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
}

func testImmutableConfig(dir string) config.Config {
	cfg := config.ADRPreset()
	cfg.Dir = filepath.Join(dir, "docs", "adr")
	cfg.Edges[0].Inverse = testInverseKey
	return cfg
}

func testCheckImmutable(t *testing.T, dir string, repo *vcs.Repo) []model.Finding {
	t.Helper()
	findings, err := CheckImmutable(repo, testImmutableConfig(dir), "HEAD", dir)
	if err != nil {
		t.Fatalf("CheckImmutable: %v", err)
	}
	return findings
}

func TestCheckImmutable(t *testing.T) {
	corpus := map[string]string{
		"docs/adr/0001-serve-images-from-the-application.md": testAcceptedDoc,
		"docs/adr/0002-serve-images-from-a-cdn.md":           testProposedDoc,
	}

	t.Run("an untouched corpus reports nothing", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)

		if got := testCheckImmutable(t, dir, repo); len(got) != 0 {
			t.Fatalf("findings = %+v, want none", got)
		}
	})

	t.Run("a new document is always allowed", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		testWriteFiles(t, dir, map[string]string{"docs/adr/0003-new.md": testProposedDoc})

		if got := testCheckImmutable(t, dir, repo); len(got) != 0 {
			t.Fatalf("findings = %+v, want none", got)
		}
	})

	t.Run("a document that was not accepted may change freely", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		testWriteFiles(t, dir, map[string]string{
			"docs/adr/0002-serve-images-from-a-cdn.md": strings.Replace(testProposedDoc, "A CDN fronts", "Nothing fronts", 1),
		})

		if got := testCheckImmutable(t, dir, repo); len(got) != 0 {
			t.Fatalf("findings = %+v, want none", got)
		}
	})

	t.Run("appending to the body is allowed", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		testWriteFiles(t, dir, map[string]string{
			"docs/adr/0001-serve-images-from-the-application.md": testAcceptedDoc + "\n## Consequences\n\nImage traffic shares the request pool.\n",
		})

		if got := testCheckImmutable(t, dir, repo); len(got) != 0 {
			t.Fatalf("findings = %+v, want none", got)
		}
	})

	t.Run("appending to a document that had no body is allowed", func(t *testing.T) {
		name := "docs/adr/0001-serve-images-from-the-application.md"
		dir, repo := testImmutableRepo(t, map[string]string{name: testBodylessDoc})
		testWriteFiles(t, dir, map[string]string{name: testBodylessDoc + "# Serve images from the application\n"})

		if got := testCheckImmutable(t, dir, repo); len(got) != 0 {
			t.Fatalf("findings = %+v, want none", got)
		}
	})

	t.Run("changing the status value is allowed", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		testWriteFiles(t, dir, map[string]string{
			"docs/adr/0001-serve-images-from-the-application.md": strings.Replace(testAcceptedDoc, "status: accepted", "status: superseded", 1),
		})

		if got := testCheckImmutable(t, dir, repo); len(got) != 0 {
			t.Fatalf("findings = %+v, want none", got)
		}
	})

	t.Run("adding an entry under an inverse key is allowed", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		testWriteFiles(t, dir, map[string]string{
			"docs/adr/0001-serve-images-from-the-application.md": strings.Replace(
				testAcceptedDoc, "status: accepted", "status: accepted\n"+testInverseKey+":\n  - 0002", 1),
		})

		if got := testCheckImmutable(t, dir, repo); len(got) != 0 {
			t.Fatalf("findings = %+v, want none", got)
		}
	})

	t.Run("converting the file to CRLF is allowed", func(t *testing.T) {
		name := "docs/adr/0001-serve-images-from-the-application.md"
		dir, repo := testImmutableRepo(t, corpus)
		testWriteFiles(t, dir, map[string]string{name: strings.ReplaceAll(testAcceptedDoc, "\n", "\r\n")})

		if got := testCheckImmutable(t, dir, repo); len(got) != 0 {
			t.Fatalf("findings = %+v, want none", got)
		}
	})

	t.Run("reordering frontmatter keys without changing a value is allowed", func(t *testing.T) {
		name := "docs/adr/0001-serve-images-from-the-application.md"
		dir, repo := testImmutableRepo(t, corpus)
		reordered := strings.Replace(testAcceptedDoc,
			"title: Serve images from the application\nstatus: accepted\ndate: 2025-01-01\n",
			"date: 2025-01-01\nstatus: accepted\ntitle: Serve images from the application\n", 1)
		testWriteFiles(t, dir, map[string]string{name: reordered})

		if got := testCheckImmutable(t, dir, repo); len(got) != 0 {
			t.Fatalf("findings = %+v, want none", got)
		}
	})

	t.Run("gaining a trailing newline is allowed", func(t *testing.T) {
		name := "docs/adr/0001-serve-images-from-the-application.md"
		dir, repo := testImmutableRepo(t, corpus)
		testWriteFiles(t, dir, map[string]string{name: testAcceptedDoc + "\n"})

		if got := testCheckImmutable(t, dir, repo); len(got) != 0 {
			t.Fatalf("findings = %+v, want none", got)
		}
	})

	t.Run("a document outside the documents directory is not the check's business", func(t *testing.T) {
		note := "notes/0002-a-note.md"
		dir, repo := testImmutableRepo(t, map[string]string{
			"docs/adr/0001-serve-images-from-the-application.md": testAcceptedDoc,
			note: testAcceptedDoc,
		})
		testWriteFiles(t, dir, map[string]string{
			note: strings.Replace(testAcceptedDoc, "The application resizes", "A CDN resizes", 1),
		})

		if got := testCheckImmutable(t, dir, repo); len(got) != 0 {
			t.Fatalf("findings = %+v, want none", got)
		}
	})

	t.Run("a diverged branch is compared against the merge base", func(t *testing.T) {
		name := "docs/adr/0001-serve-images-from-the-application.md"
		dir, repo := testImmutableRepo(t, corpus)
		trunk := strings.TrimSpace(testGit(t, dir, "rev-parse", "--abbrev-ref", "HEAD"))
		testGit(t, dir, "checkout", "--quiet", "-b", "other")
		testWriteFiles(t, dir, map[string]string{
			name: testAcceptedDoc + "\n## Consequences\n\nImage traffic shares the request pool.\n",
		})
		testCommit(t, dir, "the branch revision")
		testGit(t, dir, "checkout", "--quiet", trunk)

		findings, err := CheckImmutable(repo, testImmutableConfig(dir), "other", dir)
		if err != nil {
			t.Fatalf("CheckImmutable: %v", err)
		}
		// The working tree is the merge base, so it has grown by nothing; only a
		// comparison against the branch tip would call that a rewrite.
		if len(findings) != 0 {
			t.Fatalf("findings = %+v, want none", findings)
		}
	})

	t.Run("rewriting the body is a violation", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		testWriteFiles(t, dir, map[string]string{
			"docs/adr/0001-serve-images-from-the-application.md": strings.Replace(
				testAcceptedDoc, "The application resizes", "A CDN resizes", 1),
		})

		f := testAssertSingleFinding(t, testCheckImmutable(t, dir, repo),
			model.RuleImmutableViolation, model.SeverityError, "0001")
		if !strings.Contains(f.Detail, "body") {
			t.Errorf("detail = %q, want it to name the body", f.Detail)
		}
		if f.Location.Line != 11 {
			t.Errorf("location = %+v, want the first line the body diverges at", f.Location)
		}
	})

	t.Run("changing another frontmatter key is a violation", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		testWriteFiles(t, dir, map[string]string{
			"docs/adr/0001-serve-images-from-the-application.md": strings.Replace(
				testAcceptedDoc, "title: Serve images from the application", "title: Serve images ourselves", 1),
		})

		f := testAssertSingleFinding(t, testCheckImmutable(t, dir, repo),
			model.RuleImmutableViolation, model.SeverityError, "0001")
		if !strings.Contains(f.Detail, "title") {
			t.Errorf("detail = %q, want it to name the key", f.Detail)
		}
		if f.Location.Line != 2 {
			t.Errorf("location = %+v, want the line of the key that changed", f.Location)
		}
	})

	t.Run("removing an entry under an inverse key is a violation", func(t *testing.T) {
		withInverse := map[string]string{
			"docs/adr/0001-serve-images-from-the-application.md": strings.Replace(
				testAcceptedDoc, "status: accepted", "status: accepted\n"+testInverseKey+":\n  - 0002", 1),
		}
		dir, repo := testImmutableRepo(t, withInverse)
		testWriteFiles(t, dir, map[string]string{
			"docs/adr/0001-serve-images-from-the-application.md": testAcceptedDoc,
		})

		f := testAssertSingleFinding(t, testCheckImmutable(t, dir, repo),
			model.RuleImmutableViolation, model.SeverityError, "0001")
		if !strings.Contains(f.Detail, testInverseKey) {
			t.Errorf("detail = %q, want it to name the inverse key", f.Detail)
		}
	})

	t.Run("deleting an accepted document is a violation", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		if err := os.Remove(filepath.Join(dir, "docs", "adr", "0001-serve-images-from-the-application.md")); err != nil {
			t.Fatalf("remove: %v", err)
		}

		f := testAssertSingleFinding(t, testCheckImmutable(t, dir, repo),
			model.RuleImmutableViolation, model.SeverityError, "0001")
		if !strings.Contains(f.Detail, "deleted") {
			t.Errorf("detail = %q, want it to say the document was deleted", f.Detail)
		}
	})

	t.Run("renaming a closed document and rewriting it is a violation", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		renamed := "docs/adr/0001-serve-images-ourselves.md"
		testGit(t, dir, "mv", "docs/adr/0001-serve-images-from-the-application.md", renamed)
		testWriteFiles(t, dir, map[string]string{
			renamed: strings.Replace(testAcceptedDoc, "The application resizes", "A CDN resizes", 1),
		})

		testAssertSingleFinding(t, testCheckImmutable(t, dir, repo),
			model.RuleImmutableViolation, model.SeverityError, "0001")
	})

	t.Run("findings name the document the way a caller would type it", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		if err := os.Remove(filepath.Join(dir, "docs", "adr", "0001-serve-images-from-the-application.md")); err != nil {
			t.Fatalf("remove: %v", err)
		}

		got := testCheckImmutable(t, dir, repo)
		want := "docs/adr/0001-serve-images-from-the-application.md"
		if len(got) != 1 || got[0].Location.Path != want {
			t.Fatalf("findings = %+v, want the path %q", got, want)
		}
	})

	// git reports the repository root with symlinks resolved, so a caller
	// standing in a linked directory (macOS puts every temp dir behind one)
	// must still be answered relative to where they stand.
	t.Run("a root reached through a symlink is still answered relatively", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlinks need a privilege on Windows")
		}
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("git is not on PATH")
		}
		real := t.TempDir()
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(real, link); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		testGit(t, link, "init", "--quiet")
		testWriteFiles(t, link, corpus)
		testCommit(t, link, "the first revision")
		repo, err := vcs.Open(filepath.Join(link, "docs", "adr"))
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		if err := os.Remove(filepath.Join(link, "docs", "adr", "0001-serve-images-from-the-application.md")); err != nil {
			t.Fatalf("remove: %v", err)
		}

		got := testCheckImmutable(t, link, repo)
		want := "docs/adr/0001-serve-images-from-the-application.md"
		if len(got) != 1 || got[0].Location.Path != want {
			t.Fatalf("findings = %+v, want the path %q", got, want)
		}
	})

	t.Run("appendable edge key allows adding key and appending entries while forbidding removals and edits", func(t *testing.T) {
		amendsConfig := func(dir string, appendable bool, withAttr bool) config.Config {
			cfg := testImmutableConfig(dir)
			spec := config.EdgeSpec{
				Name:       "amends",
				Key:        "amends",
				Direction:  config.DirectionForward,
				Appendable: appendable,
			}
			if withAttr {
				spec.Attrs = map[string]config.EdgeAttrSpec{
					"reason": {OneOf: []string{"conflict", "vocabulary"}},
				}
			}
			cfg.Edges = append(cfg.Edges, spec)
			return cfg
		}
		docPath := "docs/adr/0001-serve-images-from-the-application.md"

		t.Run("adding the key on a frozen document passes", func(t *testing.T) {
			dir, repo := testImmutableRepo(t, corpus)
			testWriteFiles(t, dir, map[string]string{
				docPath: strings.Replace(testAcceptedDoc, "status: accepted", "status: accepted\namends:\n  - 0002", 1),
			})

			findings, err := CheckImmutable(repo, amendsConfig(dir, true, false), "HEAD", dir)
			if err != nil {
				t.Fatalf("CheckImmutable: %v", err)
			}
			if len(findings) != 0 {
				t.Fatalf("findings = %+v, want none", findings)
			}
		})

		t.Run("appending an entry to an existing key passes", func(t *testing.T) {
			initial := map[string]string{
				docPath: strings.Replace(testAcceptedDoc, "status: accepted", "status: accepted\namends:\n  - 0002", 1),
			}
			dir, repo := testImmutableRepo(t, initial)
			testWriteFiles(t, dir, map[string]string{
				docPath: strings.Replace(testAcceptedDoc, "status: accepted", "status: accepted\namends:\n  - 0002\n  - 0003", 1),
			})

			findings, err := CheckImmutable(repo, amendsConfig(dir, true, false), "HEAD", dir)
			if err != nil {
				t.Fatalf("CheckImmutable: %v", err)
			}
			if len(findings) != 0 {
				t.Fatalf("findings = %+v, want none", findings)
			}
		})

		t.Run("removing an entry fails", func(t *testing.T) {
			initial := map[string]string{
				docPath: strings.Replace(testAcceptedDoc, "status: accepted", "status: accepted\namends:\n  - 0002\n  - 0003", 1),
			}
			dir, repo := testImmutableRepo(t, initial)
			testWriteFiles(t, dir, map[string]string{
				docPath: strings.Replace(testAcceptedDoc, "status: accepted", "status: accepted\namends:\n  - 0002", 1),
			})

			findings, err := CheckImmutable(repo, amendsConfig(dir, true, false), "HEAD", dir)
			if err != nil {
				t.Fatalf("CheckImmutable: %v", err)
			}
			f := testAssertSingleFinding(t, findings, model.RuleImmutableViolation, model.SeverityError, "0001")
			if !strings.Contains(f.Detail, "amends") || !strings.Contains(f.Detail, "0003") {
				t.Errorf("detail = %q, want it to name amends and 0003", f.Detail)
			}
		})

		t.Run("replacing an entry fails", func(t *testing.T) {
			initial := map[string]string{
				docPath: strings.Replace(testAcceptedDoc, "status: accepted", "status: accepted\namends:\n  - 0002", 1),
			}
			dir, repo := testImmutableRepo(t, initial)
			testWriteFiles(t, dir, map[string]string{
				docPath: strings.Replace(testAcceptedDoc, "status: accepted", "status: accepted\namends:\n  - 0003", 1),
			})

			findings, err := CheckImmutable(repo, amendsConfig(dir, true, false), "HEAD", dir)
			if err != nil {
				t.Fatalf("CheckImmutable: %v", err)
			}
			f := testAssertSingleFinding(t, findings, model.RuleImmutableViolation, model.SeverityError, "0001")
			if !strings.Contains(f.Detail, "amends") || !strings.Contains(f.Detail, "0002") {
				t.Errorf("detail = %q, want it to name amends and 0002", f.Detail)
			}
		})

		t.Run("same additions without appendable still fail", func(t *testing.T) {
			dir, repo := testImmutableRepo(t, corpus)
			testWriteFiles(t, dir, map[string]string{
				docPath: strings.Replace(testAcceptedDoc, "status: accepted", "status: accepted\namends:\n  - 0002", 1),
			})

			findings, err := CheckImmutable(repo, amendsConfig(dir, false, false), "HEAD", dir)
			if err != nil {
				t.Fatalf("CheckImmutable: %v", err)
			}
			testAssertSingleFinding(t, findings, model.RuleImmutableViolation, model.SeverityError, "0001")

			initial := map[string]string{
				docPath: strings.Replace(testAcceptedDoc, "status: accepted", "status: accepted\namends:\n  - 0002", 1),
			}
			dir2, repo2 := testImmutableRepo(t, initial)
			testWriteFiles(t, dir2, map[string]string{
				docPath: strings.Replace(testAcceptedDoc, "status: accepted", "status: accepted\namends:\n  - 0002\n  - 0003", 1),
			})

			findings2, err := CheckImmutable(repo2, amendsConfig(dir2, false, false), "HEAD", dir2)
			if err != nil {
				t.Fatalf("CheckImmutable: %v", err)
			}
			testAssertSingleFinding(t, findings2, model.RuleImmutableViolation, model.SeverityError, "0001")
		})

		t.Run("attributed entry appended passes and attributed entry modified fails", func(t *testing.T) {
			initial := map[string]string{
				docPath: strings.Replace(testAcceptedDoc, "status: accepted",
					"status: accepted\namends:\n  - ref: \"0002\"\n    reason: conflict", 1),
			}
			dir, repo := testImmutableRepo(t, initial)
			testWriteFiles(t, dir, map[string]string{
				docPath: strings.Replace(testAcceptedDoc, "status: accepted",
					"status: accepted\namends:\n  - ref: \"0002\"\n    reason: conflict\n  - ref: \"0003\"\n    reason: vocabulary", 1),
			})
			findings, err := CheckImmutable(repo, amendsConfig(dir, true, true), "HEAD", dir)
			if err != nil {
				t.Fatalf("CheckImmutable: %v", err)
			}
			if len(findings) != 0 {
				t.Fatalf("findings = %+v, want none when appending attributed entry", findings)
			}

			testWriteFiles(t, dir, map[string]string{
				docPath: strings.Replace(testAcceptedDoc, "status: accepted",
					"status: accepted\namends:\n  - ref: \"0002\"\n    reason: vocabulary", 1),
			})
			findings, err = CheckImmutable(repo, amendsConfig(dir, true, true), "HEAD", dir)
			if err != nil {
				t.Fatalf("CheckImmutable: %v", err)
			}
			f := testAssertSingleFinding(t, findings, model.RuleImmutableViolation, model.SeverityError, "0001")
			if !strings.Contains(f.Detail, "amends") || !strings.Contains(f.Detail, "0002") {
				t.Errorf("detail = %q, want it to name amends and 0002", f.Detail)
			}
		})
	})

	t.Run("retracts on a frozen record cannot be rewritten", func(t *testing.T) {
		docPath := filepath.ToSlash(filepath.Join("docs", "adr", "0003-retract.md"))
		retractDoc := "---\ntitle: Retract wrong edge\nstatus: accepted\ndate: 2025-03-01\nretracts:\n  - from: \"0001\"\n    edge: supersedes\n    to: \"0002\"\n---\n\n# Retract wrong edge\n"
		dir, repo := testImmutableRepo(t, map[string]string{docPath: retractDoc})

		edited := strings.Replace(retractDoc, "to: \"0002\"", "to: \"0004\"", 1)
		testWriteFiles(t, dir, map[string]string{docPath: edited})

		findings, err := CheckImmutable(repo, testImmutableConfig(dir), "HEAD", dir)
		if err != nil {
			t.Fatalf("CheckImmutable: %v", err)
		}
		f := testAssertSingleFinding(t, findings, model.RuleImmutableViolation, model.SeverityError, "0003")
		if !strings.Contains(f.Detail, config.KeyRetracts) {
			t.Errorf("detail = %q, want it to name %q", f.Detail, config.KeyRetracts)
		}
	})
}

func testSpecImmutableConfig(dir string) config.Config {
	cfg := config.SpecPreset()
	dirs := make(map[string]string, len(cfg.Kinds))
	for name, spec := range cfg.Kinds {
		dirs[name] = filepath.Join(dir, filepath.FromSlash(spec.Dir))
	}
	return cfg.Reroot(dirs)
}

func TestCheckImmutableSpecPreset(t *testing.T) {
	const (
		conformPath = "spec/conform/uz-v-001.md"
		conformDoc  = "---\nid: conform/uz-v-001\ntitle: Verify evidence on every claim\ntest: tests/uz_v_001_test.go\nenforces:\n  - UZ-V-001\n---\n\n# Conformance check\n\nAsserts every claim carries evidence.\n"
		measurePath = "spec/measures/uz-v-001-2026-01-01.md"
		measureDoc  = "---\nid: interp/UZ-V-001@2026-01-01\ntitle: Baseline run\ndate: 2026-01-01\nmeasures:\n  - UZ-V-001\n---\n\n# Baseline\n\nAgreement 0.96 across 100 samples.\n"
	)
	corpus := map[string]string{
		conformPath: conformDoc,
		measurePath: measureDoc,
	}

	t.Run("untouched statusless conform and measure records pass", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)

		got, err := CheckImmutable(repo, testSpecImmutableConfig(dir), "HEAD", dir)
		if err != nil {
			t.Fatalf("CheckImmutable: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("findings = %+v, want none", got)
		}
	})

	t.Run("editing statusless conform body reports immutable_violation", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		testWriteFiles(t, dir, map[string]string{
			conformPath: strings.Replace(conformDoc, "Asserts every claim", "Skips optional claims", 1),
		})

		got, err := CheckImmutable(repo, testSpecImmutableConfig(dir), "HEAD", dir)
		if err != nil {
			t.Fatalf("CheckImmutable: %v", err)
		}
		f := testAssertSingleFinding(t, got, model.RuleImmutableViolation, model.SeverityError, "conform/uz-v-001")
		if !strings.Contains(f.Detail, "body") {
			t.Errorf("detail = %q, want it to name the body", f.Detail)
		}
	})

	t.Run("editing statusless conform frontmatter reports immutable_violation", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		testWriteFiles(t, dir, map[string]string{
			conformPath: strings.Replace(conformDoc, "tests/uz_v_001_test.go", "tests/other_test.go", 1),
		})

		got, err := CheckImmutable(repo, testSpecImmutableConfig(dir), "HEAD", dir)
		if err != nil {
			t.Fatalf("CheckImmutable: %v", err)
		}
		f := testAssertSingleFinding(t, got, model.RuleImmutableViolation, model.SeverityError, "conform/uz-v-001")
		if !strings.Contains(f.Detail, "test") {
			t.Errorf("detail = %q, want it to name test key", f.Detail)
		}
	})

	t.Run("deleting statusless conform record reports immutable_violation", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(conformPath))); err != nil {
			t.Fatalf("remove: %v", err)
		}

		got, err := CheckImmutable(repo, testSpecImmutableConfig(dir), "HEAD", dir)
		if err != nil {
			t.Fatalf("CheckImmutable: %v", err)
		}
		f := testAssertSingleFinding(t, got, model.RuleImmutableViolation, model.SeverityError, "conform/uz-v-001")
		if !strings.Contains(f.Detail, "deleted") {
			t.Errorf("detail = %q, want it to say deleted", f.Detail)
		}
	})

	t.Run("editing statusless measure body reports immutable_violation", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		testWriteFiles(t, dir, map[string]string{
			measurePath: strings.Replace(measureDoc, "Agreement 0.96", "Agreement 0.99", 1),
		})

		got, err := CheckImmutable(repo, testSpecImmutableConfig(dir), "HEAD", dir)
		if err != nil {
			t.Fatalf("CheckImmutable: %v", err)
		}
		f := testAssertSingleFinding(t, got, model.RuleImmutableViolation, model.SeverityError, "interp/UZ-V-001@2026-01-01")
		if !strings.Contains(f.Detail, "body") {
			t.Errorf("detail = %q, want it to name the body", f.Detail)
		}
	})

	t.Run("deleting statusless measure record reports immutable_violation", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(measurePath))); err != nil {
			t.Fatalf("remove: %v", err)
		}

		got, err := CheckImmutable(repo, testSpecImmutableConfig(dir), "HEAD", dir)
		if err != nil {
			t.Fatalf("CheckImmutable: %v", err)
		}
		f := testAssertSingleFinding(t, got, model.RuleImmutableViolation, model.SeverityError, "interp/UZ-V-001@2026-01-01")
		if !strings.Contains(f.Detail, "deleted") {
			t.Errorf("detail = %q, want it to say deleted", f.Detail)
		}
	})

	t.Run("adding new conform and measure records passes", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		newConform := "---\nid: conform/uz-v-002\ntitle: New check\ntest: tests/uz_v_002_test.go\n---\n\n# New check\n"
		newMeasure := "---\nid: interp/UZ-V-001@2026-02-01\ntitle: Follow-up run\ndate: 2026-02-01\n---\n\n# Follow-up\n"
		testWriteFiles(t, dir, map[string]string{
			"spec/conform/uz-v-002.md":             newConform,
			"spec/measures/uz-v-001-2026-02-01.md": newMeasure,
		})

		got, err := CheckImmutable(repo, testSpecImmutableConfig(dir), "HEAD", dir)
		if err != nil {
			t.Fatalf("CheckImmutable: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("untracked additions findings = %+v, want none", got)
		}

		// Staged additions against the base commit must pass too.
		testGit(t, dir, "add", "spec/conform/uz-v-002.md", "spec/measures/uz-v-001-2026-02-01.md")
		got, err = CheckImmutable(repo, testSpecImmutableConfig(dir), "HEAD", dir)
		if err != nil {
			t.Fatalf("CheckImmutable staged: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("staged additions findings = %+v, want none", got)
		}
	})

	t.Run("appending to a statusless conform record is allowed", func(t *testing.T) {
		dir, repo := testImmutableRepo(t, corpus)
		testWriteFiles(t, dir, map[string]string{
			conformPath: conformDoc + "\n## Notes\n\nObserved on nightly CI.\n",
		})

		got, err := CheckImmutable(repo, testSpecImmutableConfig(dir), "HEAD", dir)
		if err != nil {
			t.Fatalf("CheckImmutable: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("findings = %+v, want none", got)
		}
	})

	t.Run("kind with status_values still allows edits while proposed and freezes closed statuses using its vocabulary", func(t *testing.T) {
		const (
			proposedPath   = "spec/clauses/UZ-V-001.md"
			proposedDoc    = "---\ntitle: Draft clause\nstatus: proposed\nmodality: MUST\n---\n\n# Draft\n\nInitial wording.\n"
			acceptedPath   = "spec/clauses/UZ-V-002.md"
			acceptedDoc    = "---\ntitle: Accepted clause\nstatus: accepted\nmodality: MUST\n---\n\n# Accepted\n\nCommitted wording.\n"
			supersededPath = "spec/clauses/UZ-V-003.md"
			supersededDoc  = "---\ntitle: Superseded clause\nstatus: superseded by UZ-V-002\nmodality: MUST\n---\n\n# Old\n\nReplaced wording.\n"
		)
		dir, repo := testImmutableRepo(t, map[string]string{
			proposedPath:   proposedDoc,
			acceptedPath:   acceptedDoc,
			supersededPath: supersededDoc,
		})

		cfg := testSpecImmutableConfig(dir)
		clause := cfg.Kinds[config.KindClause]
		clause.AppendOnly = true
		cfg.Kinds[config.KindClause] = clause
		// Derived edge on status exercises kind-level status canonicalisation while top-level StatusValues is empty.
		cfg.DerivedEdges = []config.DerivedEdgeSpec{{
			Field:     config.DefaultStatusField,
			Pattern:   `(?i)^superseded[- ]by\s+(.+)$`,
			Edge:      config.EdgeSupersedes.String(),
			Direction: config.DirectionReverse,
		}}

		// Editing proposed is allowed.
		testWriteFiles(t, dir, map[string]string{
			proposedPath: strings.Replace(proposedDoc, "Initial wording.", "Revised wording.", 1),
		})
		got, err := CheckImmutable(repo, cfg, "HEAD", dir)
		if err != nil {
			t.Fatalf("CheckImmutable proposed edit: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("proposed edit findings = %+v, want none", got)
		}

		// Editing accepted and derived-superseded both fail.
		testWriteFiles(t, dir, map[string]string{
			acceptedPath:   strings.Replace(acceptedDoc, "Committed wording.", "Rewritten wording.", 1),
			supersededPath: strings.Replace(supersededDoc, "Replaced wording.", "Altered wording.", 1),
		})
		got, err = CheckImmutable(repo, cfg, "HEAD", dir)
		if err != nil {
			t.Fatalf("CheckImmutable closed edits: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("findings = %+v, want 2 violations (UZ-V-002 and UZ-V-003)", got)
		}
		wantIDs := []model.ID{"UZ-V-002", "UZ-V-003"}
		gotIDs := []model.ID{got[0].ID, got[1].ID}
		for i := range wantIDs {
			if gotIDs[i] != wantIDs[i] || got[i].Rule != model.RuleImmutableViolation {
				t.Errorf("finding[%d] = %+v, want immutable_violation on %s", i, got[i], wantIDs[i])
			}
		}
	})
}

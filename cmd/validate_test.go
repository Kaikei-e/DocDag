package cmd

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/render"
	"github.com/Kaikei-e/DocDag/model"
)

func TestValidateTextReport(t *testing.T) {
	tests := []struct {
		name     string
		fixture  string
		wantExit int
		findings []string
		summary  string
	}{
		{
			name:     "valid corpus reports no findings",
			fixture:  "ok-basic",
			wantExit: 0,
			summary:  "OK: 6 docs, 4 typed edges, no cycles",
		},
		{
			name:     "MADR corpus warns about the unstructured supersedes",
			fixture:  "ok-madr",
			wantExit: 0,
			findings: []string{"0002-store-thumbnails-on-the-local-disk.md:3: WARN unstructured_supersedes 0002:"},
			summary:  "OK: 4 docs, 3 typed edges, no cycles",
		},
		{
			name:     "superseded orphan warns without failing",
			fixture:  "superseded-orphan",
			wantExit: 0,
			findings: []string{"0001-run-migrations-during-deploy.md:3: WARN superseded_orphan 0001:"},
			summary:  "OK: 2 docs, 0 typed edges, no cycles",
		},
		{
			name:     "fan-in corpus is valid",
			fixture:  "fan-in",
			wantExit: 0,
			summary:  "OK: 3 docs, 2 typed edges, no cycles",
		},
		{
			// Every reference in this corpus is an unquoted, zero-padded
			// token. Read as YAML numbers they are octal: 0011 is 9, so the
			// supersedes edge used to land on 0009, the depends-on 0010 on
			// 0008, and the corpus reported a status drift, a dangling
			// reference and a superseded orphan about documents nobody wrote.
			name:     "unquoted zero-padded references name the documents they spell",
			fixture:  "unquoted-refs",
			wantExit: 0,
			summary:  "OK: 4 docs, 4 typed edges, no cycles",
		},
		{
			name:     "depends-on corpus is valid",
			fixture:  "depends-impact",
			wantExit: 0,
			summary:  "OK: 4 docs, 3 typed edges, no cycles",
		},
		{
			name:     "supersedes cycle fails",
			fixture:  "cycle",
			wantExit: 1,
			findings: []string{"0001-encrypt-backups-with-a-shared-key.md:4: ERROR cycle 0001:"},
		},
		{
			name:     "dangling reference fails",
			fixture:  "dangling",
			wantExit: 1,
			findings: []string{"0002-ship-logs-to-a-central-collector.md:4: ERROR dangling_ref 0002:"},
		},
		{
			name:     "duplicate identifier fails",
			fixture:  "id-collision",
			wantExit: 1,
			findings: []string{"0004-a.md:1: ERROR id_collision 0004:"},
		},
		{
			name:     "undecodable frontmatter fails",
			fixture:  "invalid-yaml",
			wantExit: 1,
			findings: []string{"0002-negotiate-api-versions-by-header.md:2: ERROR invalid_frontmatter 0002:"},
		},
		{
			name:     "an edge key that names nothing fails",
			fixture:  "empty-edge",
			wantExit: 1,
			findings: []string{
				"0002-stream-audit-events-to-append-only-storage.md:4: ERROR empty_edge 0002:",
				"0002-stream-audit-events-to-append-only-storage.md:5: ERROR empty_edge 0002:",
				"0001-write-audit-events-to-the-database.md:3: WARN superseded_orphan 0001:",
			},
		},
		{
			name:     "a withdrawn document is in the vocabulary and binds nothing",
			fixture:  "withdrawn",
			wantExit: 0,
			summary:  "OK: 2 docs, 0 typed edges, no cycles",
		},
		{
			name:     "status drift fails",
			fixture:  "status-drift",
			wantExit: 1,
			findings: []string{"0001-serve-images-from-the-application-server.md:3: ERROR status_drift 0001:"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run(t, "validate", "--dir", fixture(t, tt.fixture))
			assertExit(t, got, tt.wantExit)
			assertPrefixes(t, "findings", findingLines(got.stdout), tt.findings)
			if got.stderr != "" {
				t.Errorf("stderr = %q, want empty: validate reports through stdout", got.stderr)
			}
			all := lines(got.stdout)
			if tt.summary == "" {
				if strings.Contains(got.stdout, "OK:") {
					t.Errorf("stdout = %q, want no success summary for a failing corpus", got.stdout)
				}
				return
			}
			if len(all) == 0 || all[len(all)-1] != tt.summary {
				t.Errorf("summary line = %q, want %q", got.stdout, tt.summary)
			}
		})
	}
}

func TestValidateDanglingReferenceNamesTheMissingDocument(t *testing.T) {
	got := run(t, "validate", "--dir", fixture(t, "dangling"))
	assertExit(t, got, 1)
	detail := strings.Join(findingLines(got.stdout), "\n")
	for _, want := range []string{"0009", "supersedes"} {
		if !strings.Contains(detail, want) {
			t.Errorf("finding %q does not mention %q", detail, want)
		}
	}
}

func TestValidateReportsAStatusStringNamingAnUnknownDocument(t *testing.T) {
	// The most likely MADR authoring slip: a successor that does not exist yet.
	dir := writeDocs(t, map[string]string{
		"0001-a-decision.md": "---\ntitle: A decision\nstatus: superseded by 0099\ndate: 2025-01-01\n---\n\n# A decision\n",
		"0002-another.md":    "---\ntitle: Another decision\nstatus: accepted\ndate: 2025-02-01\n---\n\n# Another decision\n",
	})

	got := run(t, "validate", "--dir", dir)

	assertExit(t, got, 1)
	detail := strings.Join(findingLines(got.stdout), "\n")
	if !strings.Contains(detail, "0001-a-decision.md:3: ERROR dangling_ref 0001") {
		t.Errorf("findings = %q, want a dangling reference on 0001", detail)
	}
	if !strings.Contains(detail, "0099") {
		t.Errorf("findings = %q, want the missing document named", detail)
	}
}

func TestValidateSuggestsAFixUnderTheFinding(t *testing.T) {
	got := run(t, "validate", "--dir", fixture(t, "dangling"))

	assertExit(t, got, 1)
	all := lines(got.stdout)
	if len(all) != 2 {
		t.Fatalf("stdout = %q, want the finding and its fix", got.stdout)
	}
	if all[1] != "  fix: did you mean 0001?" {
		t.Errorf("fix line = %q, want the nearest document suggested", all[1])
	}
}

func TestValidateJSONCarriesTheFix(t *testing.T) {
	got := run(t, "validate", "--format", "json", "--dir", fixture(t, "status-drift"))

	assertExit(t, got, 1)
	report := decodeJSON[render.Report](t, got.stdout)
	if len(report.Findings) != 1 {
		t.Fatalf("findings = %+v, want one", report.Findings)
	}
	if !strings.HasPrefix(report.Findings[0].Fix, "set status: superseded in ") {
		t.Errorf("fix = %q, want the status change spelled out", report.Findings[0].Fix)
	}
}

func TestValidateRejectsAFrontmatterReferenceThatIsNotIdentityShaped(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"0001-a-decision.md": "---\ntitle: A decision\nstatus: superseded\ndate: 2025-01-01\n---\n\n# A decision\n",
		"0002-another.md":    "---\ntitle: Another decision\nstatus: accepted\nsupersedes:\n  - see 0001\ndate: 2025-02-01\n---\n\n# Another decision\n",
	})

	got := run(t, "validate", "--dir", dir)

	assertExit(t, got, 1)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{
		"0002-another.md:4: ERROR invalid_ref 0002:",
		"0001-a-decision.md:3: WARN superseded_orphan 0001:",
	})
}

func TestValidateUnwrapsAWikilinkedFrontmatterReference(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"0001-a-decision.md": "---\ntitle: A decision\nstatus: superseded\ndate: 2025-01-01\n---\n\n# A decision\n",
		"0002-another.md":    "---\ntitle: Another decision\nstatus: accepted\nsupersedes:\n  - \"[[0001|A decision]]\"\ndate: 2025-02-01\n---\n\n# Another decision\n",
	})

	got := run(t, "validate", "--dir", dir)

	assertExit(t, got, 0)
	assertPrefixes(t, "findings", findingLines(got.stdout), nil)
	want := "OK: 2 docs, 1 typed edges, no cycles"
	if ls := lines(got.stdout); len(ls) == 0 || ls[len(ls)-1] != want {
		t.Errorf("summary = %q, want %q", got.stdout, want)
	}
}

func TestValidateLeavesProseThatIsNotIdentityShapedAlone(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"0001-a-decision.md": "---\ntitle: A decision\nstatus: accepted\ndate: 2025-01-01\n---\n\n" +
			"# A decision\n\nSee [[3days-recap]], [[upstream]] and [[tool.uv.index]].\n\n```\n[[0099]]\n```\n",
	})

	got := run(t, "validate", "--dir", dir)

	assertExit(t, got, 0)
	assertPrefixes(t, "findings", findingLines(got.stdout), nil)
}

const testAcceptedDocument = "---\ntitle: Serve images from the application\nstatus: accepted\ndate: 2025-01-01\n---\n\n" +
	"# Serve images from the application\n\n## Decision Outcome\n\nThe application resizes and serves images itself.\n"

// gitRepo commits an ADR corpus so a history check has a revision to compare
// against. Identity comes from flags, so a runner without a git identity works.
func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	dir := writeDocs(t, files)
	git(t, dir, "init", "--quiet")
	git(t, dir, "add", "-A")
	git(t, dir,
		"-c", "user.name=DocDag Test",
		"-c", "user.email=test@example.test",
		"-c", "commit.gpgsign=false",
		"commit", "--quiet", "-m", "the first revision")
	return dir
}

// gitRepoAt commits a corpus on a day of the caller's choosing, so a test about
// the as-of default can tell the committer date from the clock.
func gitRepoAt(t *testing.T, day string, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	dir := writeDocs(t, files)
	git(t, dir, "init", "--quiet")
	git(t, dir, "add", "-A")
	gitCommit(t, dir, day, "the first revision")
	return dir
}

// gitCommit writes one commit dated on a day, with an identity of its own so a
// runner without a git configuration can make one.
func gitCommit(t *testing.T, dir, day, message string) {
	t.Helper()
	stamp := day + "T12:00:00+00:00"
	cmd := exec.Command("git", "-C", dir,
		"-c", "user.name=DocDag Test",
		"-c", "user.email=test@example.test",
		"-c", "commit.gpgsign=false",
		"commit", "--quiet", "-m", message)
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+filepath.Join(dir, "nonexistent-gitconfig"), "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_DATE="+stamp, "GIT_COMMITTER_DATE="+stamp)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v: %s", err, out)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+filepath.Join(dir, "nonexistent-gitconfig"), "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
}

func TestValidateImmutableSince(t *testing.T) {
	corpus := map[string]string{"docs/adr/0001-serve-images-from-the-application.md": testAcceptedDocument}

	t.Run("an untouched history passes", func(t *testing.T) {
		t.Chdir(gitRepo(t, corpus))

		got := run(t, "validate", "--immutable-since", "HEAD")

		assertExit(t, got, 0)
		assertPrefixes(t, "findings", findingLines(got.stdout), nil)
	})

	t.Run("a rewritten accepted document fails", func(t *testing.T) {
		dir := gitRepo(t, corpus)
		t.Chdir(dir)
		rewritten := strings.Replace(testAcceptedDocument, "The application resizes", "A CDN resizes", 1)
		if err := os.WriteFile(filepath.Join(dir, "docs", "adr", "0001-serve-images-from-the-application.md"), []byte(rewritten), 0o600); err != nil {
			t.Fatalf("rewrite: %v", err)
		}

		got := run(t, "validate", "--immutable-since", "HEAD")

		assertExit(t, got, 1)
		assertPrefixes(t, "findings", findingLines(got.stdout), []string{
			"0001-serve-images-from-the-application.md:11: ERROR immutable_violation 0001:",
		})
	})

	t.Run("the check is off unless it is asked for", func(t *testing.T) {
		dir := gitRepo(t, corpus)
		t.Chdir(dir)
		rewritten := strings.Replace(testAcceptedDocument, "The application resizes", "A CDN resizes", 1)
		if err := os.WriteFile(filepath.Join(dir, "docs", "adr", "0001-serve-images-from-the-application.md"), []byte(rewritten), 0o600); err != nil {
			t.Fatalf("rewrite: %v", err)
		}

		got := run(t, "validate")

		assertExit(t, got, 0)
		assertPrefixes(t, "findings", findingLines(got.stdout), nil)
	})

	t.Run("a corpus outside a repository is a configuration error", func(t *testing.T) {
		t.Chdir(writeDocs(t, corpus))

		got := run(t, "validate", "--immutable-since", "HEAD")

		assertExit(t, got, 3)
		if got.stderr == "" {
			t.Error("stderr is empty, want a diagnostic naming the missing repository")
		}
	})

	t.Run("a machine without git is a configuration error", func(t *testing.T) {
		t.Chdir(gitRepo(t, corpus))
		t.Setenv("PATH", t.TempDir())

		got := run(t, "validate", "--immutable-since", "HEAD")

		assertExit(t, got, 3)
		if got.stderr == "" {
			t.Error("stderr is empty, want a diagnostic naming the missing git")
		}
	})
}

func TestValidateRuleAlternativesAndNegation(t *testing.T) {
	dir := fixture(t, "any-of")

	got := run(t, "validate", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

	assertExit(t, got, 0)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{
		"0001-run-nightly-reports-on-the-primary.md:3: WARN unexplained_retirement 0001:",
	})
}

func TestValidateRulesOverListAttributes(t *testing.T) {
	dir := fixture(t, "list-attrs")

	got := run(t, "validate", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

	assertExit(t, got, 1)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{
		"0001-store-secrets-in-the-orchestrator.md:7: ERROR security_review_missing 0001:",
		"0002-serve-static-assets-from-the-app.md:4: WARN retired_tags_only 0002:",
	})
}

func TestValidateStructuralSeverityEscalation(t *testing.T) {
	files := map[string]string{
		"docs/adr/0001-with-frontmatter.md": "---\ntitle: With frontmatter\nstatus: accepted\ndate: 2025-01-01\n---\n\n# With frontmatter\n",
		"docs/adr/0002-bare.md":             "# Bare\n\nThis file matches the document filename pattern but carries no frontmatter.\n",
	}

	t.Run("a missing frontmatter block is a warning by default", func(t *testing.T) {
		t.Chdir(writeDocs(t, files))

		got := run(t, "validate")

		assertExit(t, got, 0)
		assertPrefixes(t, "findings", findingLines(got.stdout), []string{"0002-bare.md:1: WARN missing_frontmatter 0002:"})
	})

	t.Run("an escalated check fails the build", func(t *testing.T) {
		escalated := maps.Clone(files)
		escalated["docdag.yaml"] = "structural:\n  missing_frontmatter: error\n"
		t.Chdir(writeDocs(t, escalated))

		got := run(t, "validate")

		assertExit(t, got, 1)
		assertPrefixes(t, "findings", findingLines(got.stdout), []string{"0002-bare.md:1: ERROR missing_frontmatter 0002:"})
	})

	t.Run("lowering a check is a configuration error", func(t *testing.T) {
		lowered := maps.Clone(files)
		lowered["docdag.yaml"] = "structural:\n  cycle: warn\n"
		t.Chdir(writeDocs(t, lowered))

		got := run(t, "validate")

		assertExit(t, got, 3)
		if !strings.Contains(got.stderr, "cycle") {
			t.Errorf("stderr = %q, want it to name the check", got.stderr)
		}
	})
}

func TestValidateUnionAcyclicity(t *testing.T) {
	dir := fixture(t, "union-cycle")

	t.Run("each edge type on its own is acyclic", func(t *testing.T) {
		got := run(t, "validate", "--dir", dir)

		assertExit(t, got, 0)
		assertPrefixes(t, "findings", findingLines(got.stdout), nil)
	})

	t.Run("the union of the acyclic edge types is not", func(t *testing.T) {
		got := run(t, "validate", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

		assertExit(t, got, 1)
		assertPrefixes(t, "findings", findingLines(got.stdout), []string{
			"0001-keep-sessions-in-the-database.md:4: ERROR cycle 0001:",
		})
		detail := strings.Join(findingLines(got.stdout), "\n")
		for _, want := range []string{"supersedes", "depends-on"} {
			if !strings.Contains(detail, want) {
				t.Errorf("finding %q does not name the edge type %q", detail, want)
			}
		}
	})
}

func TestValidateUnionCycleBesideASingleTypeCycle(t *testing.T) {
	dir := fixture(t, "union-cycle-shadowed")

	got := run(t, "validate", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

	assertExit(t, got, 1)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{
		"0001-rate-limit-in-the-gateway.md:4: ERROR cycle 0001:",
		"0001-rate-limit-in-the-gateway.md:4: ERROR cycle 0001:",
	})
	detail := strings.Join(findingLines(got.stdout), "\n")
	for _, want := range []string{"supersedes cycle: 0001 -> 0002 -> 0001", "cycle over supersedes, depends-on: 0001 -> 0002 -> 0003 -> 0001"} {
		if !strings.Contains(detail, want) {
			t.Errorf("findings %q do not carry %q", detail, want)
		}
	}
}

func TestValidateEdgeCardinality(t *testing.T) {
	dir := fixture(t, "cardinality")

	t.Run("unbounded by default", func(t *testing.T) {
		got := run(t, "validate", "--dir", dir)

		assertExit(t, got, 0)
		assertPrefixes(t, "findings", findingLines(got.stdout), nil)
	})

	t.Run("a bound the corpus breaks is an error on the document that carries it", func(t *testing.T) {
		got := run(t, "validate", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

		assertExit(t, got, 1)
		assertPrefixes(t, "findings", findingLines(got.stdout), []string{
			"0001-rate-limit-per-api-key.md:3: ERROR cardinality 0001:",
		})
	})
}

func TestValidateInverseKeysMustAgreeWithTheEdges(t *testing.T) {
	dir := fixture(t, "inverse-mismatch")

	got := run(t, "validate", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

	assertExit(t, got, 1)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{
		"0001-authorize-with-a-shared-service-token.md:3: ERROR inverse_mismatch 0001:",
		"0003-pin-the-ca-bundle-in-every-image.md:4: ERROR inverse_mismatch 0003:",
	})
}

func TestValidateReferenceLayerIsOptIn(t *testing.T) {
	dir := fixture(t, "dangling-reference")

	t.Run("unconfigured, the reference layer never fails a build", func(t *testing.T) {
		got := run(t, "validate", "--dir", dir)

		assertExit(t, got, 0)
		assertPrefixes(t, "findings", findingLines(got.stdout), nil)
	})

	t.Run("configured, a link that names no document is a finding", func(t *testing.T) {
		got := run(t, "validate", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

		assertExit(t, got, 1)
		assertPrefixes(t, "findings", findingLines(got.stdout), []string{
			"0002-retry-failed-jobs-with-backoff.md:31: ERROR dangling_reference 0002:",
		})
	})
}

func TestValidateHonoursAnEmptyDerivedEdgeList(t *testing.T) {
	corpus := func(extra map[string]string) map[string]string {
		files := map[string]string{
			"docs/adr/0001-a-decision.md": "---\ntitle: A decision\nstatus: superseded by 0002\ndate: 2025-01-01\n---\n\n# A decision\n",
			"docs/adr/0002-another.md":    "---\ntitle: Another decision\nstatus: accepted\ndate: 2025-02-01\n---\n\n# Another decision\n",
		}
		for name, content := range extra {
			files[name] = content
		}
		return files
	}

	t.Run("the preset derives the edge from the status string", func(t *testing.T) {
		t.Chdir(writeDocs(t, corpus(nil)))

		got := run(t, "validate")

		assertExit(t, got, 0)
		assertPrefixes(t, "findings", findingLines(got.stdout), []string{
			"0001-a-decision.md:3: WARN unstructured_supersedes 0001:",
		})
	})

	t.Run("an empty list clears it", func(t *testing.T) {
		t.Chdir(writeDocs(t, corpus(map[string]string{"docdag.yaml": "derived_edges: []\n"})))

		got := run(t, "validate")

		assertExit(t, got, 1)
		assertPrefixes(t, "findings", findingLines(got.stdout), []string{
			"0001-a-decision.md:3: ERROR unknown_status 0001:",
		})
	})
}

func TestValidateReportsARepeatedDanglingReferenceOnce(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"docdag.yaml": "references:\n  dangling: error\n",
		"docs/adr/0001-a-decision.md": "---\ntitle: A decision\nstatus: accepted\ndate: 2025-01-01\n---\n\n" +
			"# A decision\n\nSee [[0099]] and [[0099]] again.\n",
	})
	t.Chdir(dir)

	got := run(t, "validate")

	assertExit(t, got, 1)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{
		"0001-a-decision.md:9: ERROR dangling_reference 0001:",
	})
}

func TestValidateRejectsAStatusThatOnlyOpensWithAVocabularyWord(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"0001-a-decision.md": "---\ntitle: A decision\nstatus: accepted by the architecture board\ndate: 2025-01-01\n---\n\n# A decision\n",
	})

	got := run(t, "validate", "--dir", dir)

	assertExit(t, got, 1)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{"0001-a-decision.md:3: ERROR unknown_status 0001:"})
}

func TestValidateReportsUnmanagedFilesWithoutManagingThem(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"0001-a-decision.md": "---\ntitle: A decision\nstatus: accepted\ndate: 2025-01-01\n---\n\n# A decision\n",
		"template-v2.md":     "---\ntitle: Template\nstatus: proposed\n---\n\n# Template\n",
		"notes-2024.md":      "---\ntitle: Notes\nstatus: accepted\n---\n\n# Notes\n",
	})

	got := run(t, "validate", "--dir", dir)

	assertExit(t, got, 0)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{
		"notes-2024.md:1: WARN unmanaged_file:",
		"template-v2.md:1: WARN unmanaged_file:",
	})
	want := "OK: 1 docs, 0 typed edges, no cycles"
	if ls := lines(got.stdout); len(ls) == 0 || ls[len(ls)-1] != want {
		t.Errorf("summary line = %q, want %q", got.stdout, want)
	}
}

func TestValidateCycleReportsThePath(t *testing.T) {
	got := run(t, "validate", "--dir", fixture(t, "cycle"))
	assertExit(t, got, 1)
	detail := strings.Join(findingLines(got.stdout), "\n")
	for _, want := range []string{"0001", "0002", "0003"} {
		if !strings.Contains(detail, want) {
			t.Errorf("cycle finding %q does not mention %q", detail, want)
		}
	}
}

func TestValidateJSONReport(t *testing.T) {
	type want struct {
		exit     int
		findings []model.Finding
		summary  model.Summary
	}
	tests := []struct {
		name    string
		fixture string
		want    want
	}{
		{
			name:    "valid corpus",
			fixture: "ok-basic",
			want: want{
				exit:    0,
				summary: model.Summary{Documents: 6, Edges: 4},
			},
		},
		{
			name:    "warning only corpus",
			fixture: "superseded-orphan",
			want: want{
				exit: 0,
				findings: []model.Finding{
					{Severity: model.SeverityWarn, Rule: model.RuleSupersededOrphan, ID: "0001"},
				},
				summary: model.Summary{Documents: 2, Edges: 0, Warnings: 1},
			},
		},
		{
			name:    "derived edge corpus",
			fixture: "ok-madr",
			want: want{
				exit: 0,
				findings: []model.Finding{
					{Severity: model.SeverityWarn, Rule: model.RuleUnstructuredSupersedes, ID: "0002"},
				},
				summary: model.Summary{Documents: 4, Edges: 3, Warnings: 1},
			},
		},
		{
			name:    "cyclic corpus",
			fixture: "cycle",
			want: want{
				exit: 1,
				findings: []model.Finding{
					{Severity: model.SeverityError, Rule: model.RuleCycle, ID: "0001"},
				},
				summary: model.Summary{Documents: 3, Edges: 3, Errors: 1, Cycles: 1},
			},
		},
		{
			name:    "drifted status corpus",
			fixture: "status-drift",
			want: want{
				exit: 1,
				findings: []model.Finding{
					{Severity: model.SeverityError, Rule: model.RuleStatusDrift, ID: "0001"},
				},
				summary: model.Summary{Documents: 2, Edges: 1, Errors: 1},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run(t, "validate", "--format", "json", "--dir", fixture(t, tt.fixture))
			assertExit(t, got, tt.want.exit)
			report := decodeJSON[render.Report](t, got.stdout)
			if len(report.Findings) != len(tt.want.findings) {
				t.Fatalf("findings = %+v, want %d entries", report.Findings, len(tt.want.findings))
			}
			for i, wantFinding := range tt.want.findings {
				gotFinding := report.Findings[i]
				if gotFinding.Severity != wantFinding.Severity || gotFinding.Rule != wantFinding.Rule || gotFinding.ID != wantFinding.ID {
					t.Errorf("finding %d = %+v, want severity %q rule %q id %q",
						i, gotFinding, wantFinding.Severity, wantFinding.Rule, wantFinding.ID)
				}
				if gotFinding.Detail == "" {
					t.Errorf("finding %d has an empty detail", i)
				}
			}
			if report.Summary != tt.want.summary {
				t.Errorf("summary = %+v, want %+v", report.Summary, tt.want.summary)
			}
		})
	}
}

func TestValidateOrdersFindingsBySeverityThenLocation(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"0001-alpha.md":   "---\ntitle: Alpha\nstatus: superseded\ndate: 2025-01-01\n---\n\n# Alpha\n",
		"0002-beta.md":    "---\ntitle: Beta\nstatus: accepted\nsupersedes:\n  - 0009\ndate: 2025-01-02\n---\n\n# Beta\n",
		"0003-gamma.md":   "---\ntitle: Gamma\nstatus: accepted\ndate: 2025-01-03\n---\n\n# Gamma\n",
		"0004-delta.md":   "---\ntitle: Delta\nstatus: accepted\nsupersedes:\n  - 0003\ndate: 2025-01-04\n---\n\n# Delta\n",
		"0005-epsilon.md": "---\ntitle: Epsilon\nstatus: accepted\nsupersedes:\n  - 0008\ndate: 2025-01-05\n---\n\n# Epsilon\n",
	})

	got := run(t, "validate", "--dir", dir)
	assertExit(t, got, 1)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{
		"0002-beta.md:4: ERROR dangling_ref 0002:",
		"0003-gamma.md:3: ERROR status_drift 0003:",
		"0005-epsilon.md:4: ERROR dangling_ref 0005:",
		"0001-alpha.md:3: WARN superseded_orphan 0001:",
	})

	again := run(t, "validate", "--dir", dir)
	if again.stdout != got.stdout {
		t.Errorf("validate output is not deterministic:\nfirst:\n%s\nsecond:\n%s", got.stdout, again.stdout)
	}
}

// testMixedCorpus holds one problem per document plus one document with none,
// so a filtered report can be told from an unfiltered one.
func testMixedCorpus(t *testing.T) string {
	t.Helper()
	return writeDocs(t, map[string]string{
		"0001-alpha.md": "---\ntitle: Alpha\nstatus: superseded\ndate: 2025-01-01\n---\n\n# Alpha\n",
		"0002-beta.md":  "---\ntitle: Beta\nstatus: accepted\nsupersedes:\n  - 0009\ndate: 2025-01-02\n---\n\n# Beta\n",
		"0003-gamma.md": "---\ntitle: Gamma\nstatus: accepted\ndate: 2025-01-03\n---\n\n# Gamma\n",
		"0004-delta.md": "---\ntitle: Delta\nstatus: accepted\nsupersedes:\n  - 0003\ndate: 2025-01-04\n---\n\n# Delta\n",
		"0007-zeta.md":  "---\ntitle: Zeta\nstatus: accepted\ndate: 2025-01-07\n---\n\n# Zeta\n",
	})
}

func TestValidateTouchingReportsOnlyTheFindingsAboutThePath(t *testing.T) {
	dir := testMixedCorpus(t)

	got := run(t, "validate", "--touching", filepath.Join(dir, "0002-beta.md"), "--dir", dir)

	assertExit(t, got, 1)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{"0002-beta.md:4: ERROR dangling_ref 0002:"})
	if !strings.Contains(got.stderr, "(2 findings hidden)") {
		t.Errorf("stderr = %q, want the hidden findings counted", got.stderr)
	}
}

func TestValidateTouchingKeepsTheNeighboursOfTheChangedDocument(t *testing.T) {
	dir := testMixedCorpus(t)

	got := run(t, "validate", "--touching", filepath.Join(dir, "0004-delta.md"), "--dir", dir)

	assertExit(t, got, 1)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{"0003-gamma.md:3: ERROR status_drift 0003:"})
}

func TestValidateTouchingExitsOnTheWholeCorpus(t *testing.T) {
	dir := testMixedCorpus(t)

	got := run(t, "validate", "--touching", filepath.Join(dir, "0007-zeta.md"), "--dir", dir)

	assertExit(t, got, 1)
	assertPrefixes(t, "findings", findingLines(got.stdout), nil)
	if !strings.Contains(got.stderr, "(3 findings hidden)") {
		t.Errorf("stderr = %q, want every finding counted as hidden", got.stderr)
	}
}

func TestValidateTouchingCountsASingleHiddenFindingInTheSingular(t *testing.T) {
	dir := testMixedCorpus(t)

	got := run(t, "validate",
		"--touching", filepath.Join(dir, "0001-alpha.md"),
		"--touching", filepath.Join(dir, "0002-beta.md"),
		"--dir", dir)

	assertExit(t, got, 1)
	if !strings.Contains(got.stderr, "(1 finding hidden)") {
		t.Errorf("stderr = %q, want the one hidden finding counted in the singular", got.stderr)
	}
}

func TestValidateTouchingTakesADirectoryAndSeveralPaths(t *testing.T) {
	dir := testMixedCorpus(t)

	whole := run(t, "validate", "--touching", dir, "--dir", dir)
	assertExit(t, whole, 1)
	if whole.stderr != "" {
		t.Errorf("stderr = %q, want nothing hidden when the whole directory is named", whole.stderr)
	}

	two := run(t, "validate",
		"--touching", filepath.Join(dir, "0001-alpha.md"),
		"--touching", filepath.Join(dir, "0002-beta.md"),
		"--dir", dir)

	assertExit(t, two, 1)
	assertPrefixes(t, "findings", findingLines(two.stdout), []string{
		"0002-beta.md:4: ERROR dangling_ref 0002:",
		"0001-alpha.md:3: WARN superseded_orphan 0001:",
	})
}

func TestValidateUnknownStatus(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"0001-known-status.md":   "---\ntitle: Known status\nstatus: accepted\ndate: 2025-01-01\n---\n\n# Known status\n",
		"0002-unknown-status.md": "---\ntitle: Unknown status\nstatus: retired\ndate: 2025-01-02\n---\n\n# Unknown status\n",
		"0003-absent-status.md":  "---\ntitle: Absent status\ndate: 2025-01-03\n---\n\n# Absent status\n",
	})

	got := run(t, "validate", "--dir", dir)
	assertExit(t, got, 1)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{"0002-unknown-status.md:3: ERROR unknown_status 0002:"})
}

func TestValidateMissingFrontmatter(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"0001-with-frontmatter.md": "---\ntitle: With frontmatter\nstatus: accepted\ndate: 2025-01-01\n---\n\n# With frontmatter\n",
		"0002-bare.md":             "# Bare\n\nThis file matches the document filename pattern but carries no frontmatter.\n",
		"notes.md":                 "# Notes\n\nThis file is not a managed document and is skipped entirely.\n",
	})

	got := run(t, "validate", "--dir", dir)
	assertExit(t, got, 0)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{
		"0002-bare.md:1: WARN missing_frontmatter 0002:",
		"notes.md:1: WARN unmanaged_file:",
	})
	want := "OK: 2 docs, 0 typed edges, no cycles"
	if ls := lines(got.stdout); len(ls) == 0 || ls[len(ls)-1] != want {
		t.Errorf("summary line = %q, want %q: unmanaged files are skipped", got.stdout, want)
	}
}

func TestValidateJSONReportCarriesLocations(t *testing.T) {
	got := run(t, "validate", "--format", "json", "--dir", fixture(t, "status-drift"))

	assertExit(t, got, 1)
	report := decodeJSON[render.Report](t, got.stdout)
	if report.SchemaVersion != render.ReportSchemaVersion {
		t.Errorf("schema_version = %d, want %d", report.SchemaVersion, render.ReportSchemaVersion)
	}
	if report.PresetVersion != config.ADRPresetVersion {
		t.Errorf("preset_version = %d, want the preset's %d", report.PresetVersion, config.ADRPresetVersion)
	}
	if len(report.Findings) != 1 {
		t.Fatalf("findings = %+v, want one", report.Findings)
	}
	loc := report.Findings[0].Location
	if filepath.Base(loc.Path) != "0001-serve-images-from-the-application-server.md" {
		t.Errorf("location path = %q, want the drifted document", loc.Path)
	}
	if loc.Line != 3 {
		t.Errorf("location line = %d, want the status key line", loc.Line)
	}
}

func TestValidateJSONReportRelatesTheCollidingFiles(t *testing.T) {
	got := run(t, "validate", "--format", "json", "--dir", fixture(t, "id-collision"))

	assertExit(t, got, 1)
	report := decodeJSON[render.Report](t, got.stdout)
	if len(report.Findings) != 1 {
		t.Fatalf("findings = %+v, want one", report.Findings)
	}
	f := report.Findings[0]
	if filepath.Base(f.Location.Path) != "0004-a.md" {
		t.Errorf("location = %+v, want the lexically first path", f.Location)
	}
	if len(f.Related) != 1 || filepath.Base(f.Related[0].Path) != "0004-b.md" {
		t.Errorf("related = %+v, want the colliding peer", f.Related)
	}
}

func TestValidateGitHubFormat(t *testing.T) {
	got := run(t, "validate", "--format", "github", "--dir", fixture(t, "status-drift"))

	assertExit(t, got, 1)
	all := lines(got.stdout)
	if len(all) != 1 {
		t.Fatalf("stdout = %q, want one annotation and no summary for a failing corpus", got.stdout)
	}
	for _, want := range []string{
		"::error file=",
		"0001-serve-images-from-the-application-server.md",
		"line=3",
		"title=status_drift",
		"::0001: has inbound supersedes but status is not superseded",
	} {
		if !strings.Contains(all[0], want) {
			t.Errorf("annotation = %q, want it to contain %q", all[0], want)
		}
	}
	if strings.Contains(all[0], "col=") {
		t.Errorf("annotation = %q, want an unknown column omitted", all[0])
	}
}

func TestValidateGitHubFormatEndsWithTheSummary(t *testing.T) {
	got := run(t, "validate", "--format", "github", "--dir", fixture(t, "ok-madr"))

	assertExit(t, got, 0)
	all := lines(got.stdout)
	if len(all) != 2 {
		t.Fatalf("stdout = %q, want one annotation and the summary", got.stdout)
	}
	if !strings.HasPrefix(all[0], "::warning file=") {
		t.Errorf("annotation = %q, want a warning workflow command", all[0])
	}
	if all[1] != "OK: 4 docs, 3 typed edges, no cycles" {
		t.Errorf("summary = %q, want the text summary", all[1])
	}
}

func TestValidateRDJSONFormat(t *testing.T) {
	type diagnostic struct {
		Message  string `json:"message"`
		Severity string `json:"severity"`
		Location struct {
			Path  string `json:"path"`
			Range struct {
				Start struct {
					Line int `json:"line"`
				} `json:"start"`
			} `json:"range"`
		} `json:"location"`
		Code struct {
			Value string `json:"value"`
		} `json:"code"`
	}
	type result struct {
		Source struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"source"`
		Severity    string       `json:"severity"`
		Diagnostics []diagnostic `json:"diagnostics"`
	}

	got := run(t, "validate", "--format", "rdjson", "--dir", fixture(t, "status-drift"))

	assertExit(t, got, 1)
	decoded := decodeJSON[result](t, got.stdout)
	if decoded.Source.Name != "docdag" {
		t.Errorf("source = %+v, want docdag", decoded.Source)
	}
	if decoded.Severity != "ERROR" {
		t.Errorf("severity = %q, want ERROR", decoded.Severity)
	}
	if len(decoded.Diagnostics) != 1 {
		t.Fatalf("diagnostics = %+v, want one", decoded.Diagnostics)
	}
	d := decoded.Diagnostics[0]
	if d.Code.Value != model.RuleStatusDrift {
		t.Errorf("code = %q, want the rule name", d.Code.Value)
	}
	if d.Message != "status_drift 0001: has inbound supersedes but status is not superseded" {
		t.Errorf("message = %q, want the rule, the id and the detail", d.Message)
	}
	if filepath.Base(d.Location.Path) != "0001-serve-images-from-the-application-server.md" {
		t.Errorf("path = %q, want the drifted document", d.Location.Path)
	}
	if d.Location.Range.Start.Line != 3 {
		t.Errorf("line = %d, want the status key line", d.Location.Range.Start.Line)
	}
}

func TestValidateRDJSONReportsAnEmptyCorpusAsAnEmptyDiagnosticList(t *testing.T) {
	got := run(t, "validate", "--format", "rdjson", "--dir", fixture(t, "ok-basic"))

	assertExit(t, got, 0)
	if !strings.Contains(got.stdout, `"diagnostics": []`) {
		t.Errorf("stdout = %q, want an empty diagnostic list", got.stdout)
	}
}

func TestTheReportFormatsBelongToValidateAlone(t *testing.T) {
	okBasic := fixture(t, "ok-basic")
	cases := map[string][][]string{
		"github": {{"resolve", "0001"}, {"query", "--binding"}, {"stats"}},
		"rdjson": {{"resolve", "0001"}, {"query", "--binding"}, {"stats"}, {"diff", "HEAD"}},
	}
	for format, cmds := range cases {
		for _, args := range cmds {
			t.Run(format+" "+args[0], func(t *testing.T) {
				got := run(t, append(append([]string{}, args...), "--format", format, "--dir", okBasic)...)

				assertExit(t, got, 2)
				if !strings.Contains(got.stderr, "invalid --format") {
					t.Errorf("stderr = %q, want an invalid format diagnostic", got.stderr)
				}
			})
		}
	}
}

func TestValidateProjectionsAndTheExtendedVocabulary(t *testing.T) {
	dir := fixture(t, "projections")

	got := run(t, "validate", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

	assertExit(t, got, 0)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{
		"0002-rotate-keys-every-quarter.md:3: WARN heavily_depended_on 0002:",
		"0002-rotate-keys-every-quarter.md:4: WARN orphan_must 0002:",
		"0005-use-a-managed-secret-store.md:3: WARN stale_dependency 0005:",
	})
}

func TestAProjectionReferenceCycleIsAConfigurationError(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"docdag.yaml": "projections:\n" +
			"  - name: a\n    when: {attr: {b: {eq: \"true\"}}}\n" +
			"  - name: b\n    when: {attr: {a: {eq: \"true\"}}}\n",
		"docs/adr/0001-a-decision.md": "---\ntitle: A decision\nstatus: accepted\ndate: 2025-01-01\n---\n\n# A decision\n",
	})
	t.Chdir(dir)

	got := run(t, "validate")

	assertExit(t, got, 3)
	if !strings.Contains(got.stderr, "cycle") {
		t.Errorf("stderr = %q, want it to name the projection cycle", got.stderr)
	}
}

func TestValidateEdgeAttributes(t *testing.T) {
	dir := fixture(t, "edge-attrs")

	got := run(t, "validate", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

	assertExit(t, got, 1)
	assertLines(t, "findings", findingLines(got.stdout), []string{
		`0005-retire-the-per-host-log-index.md:4: ERROR edge_attr_invalid 0005: supersedes reference "0006" attribute "reason" is "rewrite", want one of: recurrence, premise-collapse, conflict, vocabulary`,
		`0005-retire-the-per-host-log-index.md:4: ERROR edge_attr_unknown 0005: supersedes reference "0006" carries unknown attribute "note", declared: reason`,
		`0007-sample-debug-logs.md:4: ERROR edge_attr_missing 0007: supersedes reference "0008" is missing required attribute "reason"`,
		`0007-sample-debug-logs.md:6: ERROR dangling_ref 0007: depends-on reference "map[ref:0003]" does not name a document`,
		`0009-measure-sampling-agreement.md:4: ERROR edge_attr_invalid 0009: measures reference "0007" attribute "agreement" is "high", want a number`,
		`0009-measure-sampling-agreement.md:4: ERROR edge_attr_invalid 0009: measures reference "0007" attribute "expires" is "soon", want a date as YYYY-MM-DD`,
	})
}

func TestValidateRejectsAnEdgeAttributeDeclarationItCannotAnswer(t *testing.T) {
	tests := []struct {
		name  string
		attrs string
		want  string
	}{
		{name: "an unknown type", attrs: "      agreement: {type: float}\n", want: "unknown type"},
		{name: "a vocabulary on a number", attrs: "      agreement: {type: number, one_of: [high, low]}\n", want: "one_of"},
		{name: "the reserved reference key", attrs: "      ref: {required: true}\n", want: "reserved"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeDocs(t, map[string]string{
				"docdag.yaml": "edges:\n" +
					"  - name: supersedes\n    key: supersedes\n    acyclic: true\n    direction: forward\n" +
					"    attrs:\n" + tt.attrs,
				"docs/adr/0001-a-decision.md": "---\ntitle: A decision\nstatus: accepted\ndate: 2025-01-01\n---\n\n# A decision\n",
			})
			t.Chdir(dir)

			got := run(t, "validate")

			assertExit(t, got, 3)
			if !strings.Contains(got.stderr, tt.want) {
				t.Errorf("stderr = %q, want it to name %q", got.stderr, tt.want)
			}
		})
	}
}

// kindsConfig is the multi-kind corpus's configuration file. Its kind
// directories are read relative to it, so the fixture is driven by --config
// alone: there is no single documents directory for --dir to name.
func kindsConfig(t *testing.T) string {
	t.Helper()
	return filepath.Join(fixture(t, "kinds"), "docdag.yaml")
}

// specVaultConfig is the corpus written under the `spec` preset. Like every
// multi-kind corpus it is driven by --config alone: the kinds carry the
// directories, so there is none for --dir to name.
func specVaultConfig(t *testing.T) string {
	t.Helper()
	return filepath.Join(fixture(t, "spec-vault"), "docdag.yaml")
}

func TestValidateTargetConditions(t *testing.T) {
	dir := fixture(t, "target")

	got := run(t, "validate", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

	assertExit(t, got, 1)
	assertLines(t, "findings", findingLines(got.stdout), []string{
		"0003-expire-sessions-after-a-day.md:4: ERROR stale_target 0003: depends-on targets 0001, which 0002 supersedes",
		"0005-redact-session-identifiers-from-logs.md:4: ERROR stale_target 0005: amends targets 0006, which does not satisfy the edge's target condition",
	})
	// Only the leaf_of failure has a lineage to walk, so only it carries a fix.
	fixes := []string{}
	for _, line := range lines(got.stdout) {
		if strings.HasPrefix(strings.TrimSpace(line), "fix:") {
			fixes = append(fixes, strings.TrimSpace(line))
		}
	}
	assertLines(t, "fixes", fixes, []string{"fix: did you mean 0002?"})
}

func TestValidatePathConstraintsCorpus(t *testing.T) {
	dir := fixture(t, "path-constraints")

	got := run(t, "validate", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

	assertExit(t, got, 1)
	assertLines(t, "findings", findingLines(got.stdout), []string{
		"0003-retry-failed-jobs-three-times.md:4: ERROR path_mismatch 0003: amend_targets_current: amends -> ^supersedes reaches 0002, want none",
		"0004-move-poison-jobs-to-a-dead-letter-queue.md:4: ERROR path_mismatch 0004: amend_scope_consistent: amends -> depends-on reaches 0006, which depends-on does not",
	})
	if strings.Contains(got.stdout, "fix:") {
		t.Errorf("stdout = %q, want no fix: which of the two paths is wrong is not DocDag's guess", got.stdout)
	}
}

func TestValidateRejectsATargetOrPathItCannotAnswer(t *testing.T) {
	tests := []struct {
		name   string
		config string
		want   string
	}{
		{
			name: "a via nested inside a target",
			config: "edges:\n  - name: supersedes\n    key: supersedes\n    acyclic: true\n    direction: forward\n" +
				"    target:\n      via: {edge: supersedes, attr: {status: {eq: accepted}}}\n",
			want: "second hop",
		},
		{
			name: "a leaf_of naming an undeclared edge",
			config: "edges:\n  - name: supersedes\n    key: supersedes\n    acyclic: true\n    direction: forward\n" +
				"    target: {leaf_of: relates-to}\n",
			want: "leaf_of",
		},
		{
			name:   "a path of three steps",
			config: "path_constraints:\n  - name: too_long\n    path: [supersedes, supersedes, supersedes]\n    equals: none\n",
			want:   "want 1 or 2",
		},
		{
			name:   "a reversed step naming an undeclared edge",
			config: "path_constraints:\n  - name: unknown_step\n    path: [^relates-to]\n    equals: none\n",
			want:   "undeclared edge type",
		},
		{
			name:   "a set the vocabulary does not write",
			config: "path_constraints:\n  - name: everything\n    path: [supersedes]\n    equals: all\n",
			want:   "equals",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeDocs(t, map[string]string{
				"docdag.yaml":                 tt.config,
				"docs/adr/0001-a-decision.md": "---\ntitle: A decision\nstatus: accepted\ndate: 2025-01-01\n---\n\n# A decision\n",
			})
			t.Chdir(dir)

			got := run(t, "validate")

			assertExit(t, got, 3)
			if !strings.Contains(got.stderr, tt.want) {
				t.Errorf("stderr = %q, want it to name %q", got.stderr, tt.want)
			}
		})
	}
}

func TestValidateACorpusUnderTheSpecPreset(t *testing.T) {
	got := run(t, "validate", "--config", specVaultConfig(t))

	assertExit(t, got, 1)
	// Five of the eight findings come from a preset rule — a standard
	// hardening into dogma, and a revision in flight. The other three are the
	// structural things wrong with the corpus: a conformance test left
	// pointing at the clause UZ-V-004 replaced, a MUST standing against a
	// MUST_NOT about one subject, and a departure recorded until a day that has
	// passed. The weak conflict between UZ-V-006 and UZ-V-008 is not among
	// them: the vault records the exception, so the finding is suppressed.
	//
	// Three of the eight are the day's own answers, and they hold whatever day
	// the run is asked about: the premise retired in February, the departure
	// expired in August, and UZ-V-011 has been in trial since it was written.
	assertLines(t, "findings", findingLines(got.stdout), []string{
		"UZ-V-002.md:4: ERROR orphan_must UZ-V-002: is MUST or MUST_NOT and accepted but nothing enforces it",
		"UZ-V-003.md:5: ERROR stale_premise UZ-V-003: is accepted but a premise is no longer in force",
		"UZ-V-009.md:4: ERROR modality_conflict UZ-V-009: is MUST and UZ-V-010 is MUST_NOT about topic/seed-recording",
		"report-states-its-model.md:3: ERROR orphan_test conform/report-states-its-model: enforces no clause",
		"uz-v-005.md:5: ERROR stale_target conform/uz-v-005: enforces targets UZ-V-005, which UZ-V-004 supersedes",
		"UZ-V-003.md:5: WARN pending_successor UZ-V-003: a successor is declared but not yet in force; this clause remains binding until then",
		"UZ-V-004.md:3: WARN no_counterexample UZ-V-004: is accepted without a counterexample",
		"dev-0001.md:7: WARN expired_deviation dev-0001: expires 2026-08-01 has passed and the status is still accepted",
	})
	// The text report of a corpus that declares periods says which day it was
	// asked about, because the answer above depends on it.
	if !slices.Contains(lines(got.stdout), "as of "+headCommitterDay(t)) {
		t.Errorf("stdout = %q, want the as-of line a corpus with periods carries", got.stdout)
	}
}

// TestValidateShowsWhatAnExceptionSuppresses drives the defeater end to end: a
// weak conflict the corpus has answered is out of the report and out of the
// summary, and the flag shows it with the edge that answers it.
func TestValidateShowSuppressed(t *testing.T) {
	config := specVaultConfig(t)
	suppressed := "UZ-V-006.md:4: ERROR modality_conflict UZ-V-006: is MAY and UZ-V-008 is SHOULD_NOT about topic/inferential-grader, " +
		"suppressed by excepts UZ-V-006 -> UZ-V-008 (scope: only where the run also records a calibration measure)"

	t.Run("the text report carries the suppressed finding and its exception", func(t *testing.T) {
		got := run(t, "validate", "--show-suppressed", "--config", config)

		assertExit(t, got, 1)
		if !slices.Contains(findingLines(got.stdout), suppressed) {
			t.Errorf("findings = %q, want a line %q", findingLines(got.stdout), suppressed)
		}
		// A conflict already answered has nothing to type: the remedy would be
		// the edge the reader is looking at on the line above.
		for _, line := range lines(got.stdout) {
			if strings.HasPrefix(strings.TrimSpace(line), "fix: declare excepts") {
				t.Errorf("stdout = %q, want no fix on a suppressed conflict", got.stdout)
			}
		}
	})

	t.Run("the default report leaves it out", func(t *testing.T) {
		got := run(t, "validate", "--config", config)

		assertExit(t, got, 1)
		if slices.Contains(findingLines(got.stdout), suppressed) {
			t.Errorf("findings = %q, want the suppressed conflict left out", findingLines(got.stdout))
		}
	})

	t.Run("the summary counts the same either way", func(t *testing.T) {
		shown := decodeJSON[render.Report](t, run(t, "validate", "--show-suppressed", "--format", "json", "--config", config).stdout)
		hidden := decodeJSON[render.Report](t, run(t, "validate", "--format", "json", "--config", config).stdout)

		if shown.Summary != hidden.Summary {
			t.Errorf("summary = %+v with --show-suppressed, %+v without: a suppressed finding is not an open failure",
				shown.Summary, hidden.Summary)
		}
		if len(shown.Findings) != len(hidden.Findings)+1 {
			t.Errorf("findings = %d with --show-suppressed, %d without, want exactly the one suppressed conflict between them",
				len(shown.Findings), len(hidden.Findings))
		}
		for _, f := range hidden.Findings {
			if f.Suppressed {
				t.Errorf("default json carries a suppressed finding: %+v", f)
			}
		}
		var carried bool
		for _, f := range shown.Findings {
			carried = carried || f.Suppressed
		}
		if !carried {
			t.Error("json under --show-suppressed marks nothing suppressed, want the flag on the finding")
		}
	})
}

// TestValidateSuggestsTheLeafOfAStaleTarget drives the one transitive part of
// the target check through the CLI: the check itself is local, and the walk to
// the leaf of the lineage happens only to write the fix line.
func TestValidateSuggestsTheLeafOfAStaleTarget(t *testing.T) {
	got := run(t, "validate", "--config", specVaultConfig(t))

	assertExit(t, got, 1)
	want := "  fix: did you mean UZ-V-004?"
	if !slices.Contains(lines(got.stdout), want) {
		t.Errorf("stdout = %q, want a line %q", got.stdout, want)
	}
}

func TestValidateReportsTheSpecPresetRevision(t *testing.T) {
	got := run(t, "validate", "--format", "json", "--config", specVaultConfig(t))

	assertExit(t, got, 1)
	report := decodeJSON[render.Report](t, got.stdout)
	if report.PresetVersion != config.SpecPresetVersion {
		t.Errorf("preset_version = %d, want %d", report.PresetVersion, config.SpecPresetVersion)
	}
	if report.Summary.Documents != 26 {
		t.Errorf("documents = %d, want the twenty-six the eight kinds hold", report.Summary.Documents)
	}
	if report.AsOf != headCommitterDay(t) {
		t.Errorf("as_of = %q, want the day HEAD was committed on", report.AsOf)
	}
}

func TestValidateAMultiKindCorpus(t *testing.T) {
	got := run(t, "validate", "--config", kindsConfig(t))

	assertExit(t, got, 1)
	assertLines(t, "findings", findingLines(got.stdout), []string{
		`UZ-V-004.md:5: ERROR unknown_field UZ-V-004: frontmatter key "owner" is not declared by the closed kind "clause", declared: date, deviates-from, enforces, id, kind, retracts, status, supersedes, title`,
		`UZ-V-005.md:3: ERROR kind_mismatch UZ-V-005: frontmatter kind "conform" disagrees with directory kind "clause"`,
		`UZ-V-006.md:5: ERROR edge_kind_mismatch UZ-V-006: enforces source UZ-V-006 is kind "clause", want one of: conform`,
		`missing-id.md:1: ERROR id_mismatch: "missing-id" is not an identifier of kind "conform", which reads ^conform/[a-z0-9-]+$`,
		`wrong-target.md:6: ERROR edge_kind_mismatch conform/wrong-target: enforces target dev-0001 is kind "deviation", want one of: clause`,
	})
}

func TestValidateTouchingReachesEveryKindDirectory(t *testing.T) {
	kinds := fixture(t, "kinds")

	got := run(t, "validate", "--config", kindsConfig(t), "--touching", filepath.Join(kinds, "spec", "conform"))

	assertExit(t, got, 1)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{
		"missing-id.md:1: ERROR id_mismatch:",
		"wrong-target.md:6: ERROR edge_kind_mismatch conform/wrong-target:",
	})
	if !strings.Contains(got.stderr, "(3 findings hidden)") {
		t.Errorf("stderr = %q, want the findings of the other kinds counted as hidden", got.stderr)
	}
}

func TestValidateReportsAMultiKindCorpusAsJSON(t *testing.T) {
	got := run(t, "validate", "--format", "json", "--config", kindsConfig(t))

	assertExit(t, got, 1)
	report := decodeJSON[render.Report](t, got.stdout)
	if report.Summary.Documents != 9 {
		t.Errorf("documents = %d, want the nine the three kinds hold", report.Summary.Documents)
	}
	rules := map[string]bool{}
	for _, f := range report.Findings {
		rules[f.Rule] = true
	}
	for _, rule := range []string{model.RuleIDMismatch, model.RuleKindMismatch, model.RuleUnknownField, model.RuleEdgeKindMismatch} {
		if !rules[rule] {
			t.Errorf("findings = %+v, want a %s among them", report.Findings, rule)
		}
	}
}

func TestValidateRefusesTheHistoryCheckOnAMultiKindCorpus(t *testing.T) {
	got := run(t, "validate", "--config", kindsConfig(t), "--immutable-since", "HEAD")

	assertExit(t, got, 3)
	if !strings.Contains(got.stderr, "append_only") {
		t.Errorf("stderr = %q, want it to say the history check reads only append_only kinds", got.stderr)
	}
}

func TestValidateImmutableSinceOnAppendOnlyKinds(t *testing.T) {
	const conformDoc = "---\ntitle: Check that every claim carries evidence\nstatus: accepted\nid: conform/uz-v-001\ndate: 2026-02-01\n---\n\n# Check\n\nThe harness owns this record.\n"
	const configYAML = `kinds:
  conform:
    dir: spec/conform
    id: '^conform/[a-z0-9-]+$'
    append_only: true
`
	corpus := map[string]string{
		"docdag.yaml":              configYAML,
		"spec/conform/uz-v-001.md": conformDoc,
	}

	t.Run("an untouched append_only kind passes", func(t *testing.T) {
		t.Chdir(gitRepo(t, corpus))

		got := run(t, "validate", "--immutable-since", "HEAD")

		assertExit(t, got, 0)
	})

	t.Run("a rewritten append_only document fails", func(t *testing.T) {
		dir := gitRepo(t, corpus)
		t.Chdir(dir)
		rewritten := strings.Replace(conformDoc, "The harness owns", "Nobody owns", 1)
		if err := os.WriteFile(filepath.Join(dir, "spec", "conform", "uz-v-001.md"), []byte(rewritten), 0o600); err != nil {
			t.Fatalf("rewrite: %v", err)
		}

		got := run(t, "validate", "--immutable-since", "HEAD")

		assertExit(t, got, 1)
		assertPrefixes(t, "findings", findingLines(got.stdout), []string{
			"uz-v-001.md:",
		})
		if !strings.Contains(got.stdout, "immutable_violation") || !strings.Contains(got.stdout, "conform/uz-v-001") {
			t.Errorf("stdout = %q, want an immutable_violation naming conform/uz-v-001", got.stdout)
		}
	})

	t.Run("spec preset reports an edited conform document even when run outside the repo", func(t *testing.T) {
		const specConform = "---\ntitle: Check that every claim carries evidence\nkind: conform\nid: conform/uz-v-001\nenforces:\n  - UZ-V-001\ntest: test.sh\ndate: 2026-02-01\n---\n\n# Check\n\nOriginal harness record.\n"
		specCorpus := map[string]string{
			"docdag.yaml":              "preset: spec\n",
			"spec/topics/evidence.md":  "---\ntitle: Evidence\nkind: topic\nid: topic/evidence\ndate: 2026-01-01\n---\n\n# Evidence\n",
			"spec/pm/pm-0001.md":       "---\ntitle: Incident\nkind: pm\nstatus: published\ndate: 2026-01-02\n---\n\n# Incident\n",
			"spec/clauses/UZ-V-001.md": "---\ntitle: Every claim carries evidence\nkind: clause\nmodality: MUST\nstatus: accepted\nabout:\n  - topic/evidence\ncounterexample:\n  - pm-0001\nin_force_from: 2026-01-01\ndate: 2026-01-03\n---\n\n# Every claim carries evidence\n",
			"spec/conform/uz-v-001.md": specConform,
		}
		dir := gitRepo(t, specCorpus)
		rewritten := strings.Replace(specConform, "Original harness record.", "Rewritten harness record.", 1)
		if err := os.WriteFile(filepath.Join(dir, "spec", "conform", "uz-v-001.md"), []byte(rewritten), 0o600); err != nil {
			t.Fatalf("rewrite conform: %v", err)
		}

		// Run from outside the git repository via --config so an empty cfg.Dir
		// would fail to open the repository instead of accidentally inheriting cwd.
		t.Chdir(t.TempDir())
		got := run(t, "validate", "--config", filepath.Join(dir, "docdag.yaml"), "--immutable-since", "HEAD")

		assertExit(t, got, 1)
		assertPrefixes(t, "findings", findingLines(got.stdout), []string{
			"uz-v-001.md:13: ERROR immutable_violation conform/uz-v-001:",
		})
	})
}

func TestValidateRejectsADirectoryBesideKinds(t *testing.T) {
	got := run(t, "validate", "--config", kindsConfig(t), "--dir", fixture(t, "ok-basic"))

	assertExit(t, got, 3)
	if !strings.Contains(got.stderr, "kinds") {
		t.Errorf("stderr = %q, want it to say the kinds carry the directories", got.stderr)
	}
}

func TestValidateReportsADeprecatedField(t *testing.T) {
	docs := map[string]string{
		"0001-name-a-service-owner.md": "---\ntitle: Name a service owner\nstatus: accepted\nowner: platform\ndate: 2025-01-01\n---\n\n# Name a service owner\n",
	}

	t.Run("a field still inside its sunset warns and passes", func(t *testing.T) {
		dir := writeDocs(t, docs)
		cfg := writeDocs(t, map[string]string{"docdag.yaml": "preset_version: 3\nfields:\n  owner: {deprecated: true, since: 2, migrate_to: owned-by, sunset: 2999-01-01}\n"})

		got := run(t, "validate", "--dir", dir, "--config", filepath.Join(cfg, "docdag.yaml"))

		assertExit(t, got, 0)
		assertLines(t, "findings", findingLines(got.stdout), []string{
			`0001-name-a-service-owner.md:4: WARN deprecated_field 0001: frontmatter key "owner" is deprecated since preset version 2, sunset 2999-01-01`,
		})
		if !strings.Contains(got.stdout, "fix: migrate owner to owned-by") {
			t.Errorf("report = %q, want the migration named as the fix", got.stdout)
		}
	})

	t.Run("a field past its sunset fails the corpus", func(t *testing.T) {
		dir := writeDocs(t, docs)
		cfg := writeDocs(t, map[string]string{"docdag.yaml": "fields:\n  owner: {deprecated: true, sunset: 2000-01-01}\n"})

		got := run(t, "validate", "--dir", dir, "--config", filepath.Join(cfg, "docdag.yaml"))

		assertExit(t, got, 1)
		assertLines(t, "findings", findingLines(got.stdout), []string{
			`0001-name-a-service-owner.md:4: ERROR deprecated_field 0001: frontmatter key "owner" is deprecated, past its sunset 2000-01-01`,
		})
	})

	t.Run("the preset version heads the JSON report", func(t *testing.T) {
		dir := writeDocs(t, docs)
		cfg := writeDocs(t, map[string]string{"docdag.yaml": "preset_version: 3\nfields:\n  owner: {deprecated: true}\n"})

		got := run(t, "validate", "--format", "json", "--dir", dir, "--config", filepath.Join(cfg, "docdag.yaml"))

		assertExit(t, got, 0)
		report := decodeJSON[render.Report](t, got.stdout)
		if report.SchemaVersion != 2 {
			t.Errorf("schema_version = %d, want 2", report.SchemaVersion)
		}
		if report.PresetVersion != 3 {
			t.Errorf("preset_version = %d, want the configured 3", report.PresetVersion)
		}
		if len(report.Findings) != 1 || report.Findings[0].Rule != model.RuleDeprecatedField {
			t.Fatalf("findings = %+v, want the deprecation", report.Findings)
		}
	})
}

// TestValidateACorpusThatHasNotGrownIntoEveryKind covers the other half of
// adopting a preset with one line: `preset: spec` names eight directories, and
// a vault that has written clauses and subjects and nothing else has six of
// them missing. A missing directory is a kind holding no documents, not a
// corpus the tool refuses to read.
func TestValidateACorpusThatHasNotGrownIntoEveryKind(t *testing.T) {
	const clause = "---\ntitle: Every claim carries evidence\nkind: clause\nmodality: SHOULD\nstatus: accepted\nabout:\n  - topic/evidence\ndate: 2026-01-05\n---\n\n# Every claim carries evidence\n"

	t.Run("the six directories it has not written yet are empty kinds", func(t *testing.T) {
		root := writeDocs(t, map[string]string{
			"docdag.yaml": "preset: spec\n",
			docPath("spec", "clauses", "UZ-V-001.md"): clause,
			docPath("spec", "topics", "evidence.md"):  "---\ntitle: Evidence\nkind: topic\nid: topic/evidence\n---\n\n# Evidence\n",
		})

		got := run(t, "validate", "--config", filepath.Join(root, "docdag.yaml"))

		assertExit(t, got, 0)
		assertLines(t, "findings", findingLines(got.stdout), []string{
			"UZ-V-001.md:3: WARN no_counterexample UZ-V-001: is accepted without a counterexample",
		})
	})

	t.Run("the kinds that are there are still checked", func(t *testing.T) {
		root := writeDocs(t, map[string]string{
			"docdag.yaml": "preset: spec\n",
			docPath("spec", "clauses", "UZ-V-001.md"): clause,
		})

		got := run(t, "validate", "--config", filepath.Join(root, "docdag.yaml"))

		// Exit 1 is the corpus answering: the subject the clause names is not
		// there. Exit 3 would be the tool refusing to read the corpus at all.
		assertExit(t, got, 1)
		assertLines(t, "findings", findingLines(got.stdout), []string{
			"UZ-V-001.md:6: ERROR dangling_ref UZ-V-001: about reference \"topic/evidence\" does not name a document",
			"UZ-V-001.md:3: WARN no_counterexample UZ-V-001: is accepted without a counterexample",
		})
	})
}

func TestValidateEmptyCorpusIsAnError(t *testing.T) {
	t.Run("empty directory fails with exit 3 and helpful message", func(t *testing.T) {
		dir := t.TempDir()
		got := run(t, "validate", "--dir", dir)

		assertExit(t, got, 3)
		wantMsg := "no documents found in " + dir + " (matched 0 of 0 Markdown files); check dir: in docdag.yaml"
		if !strings.Contains(got.stderr, wantMsg) {
			t.Errorf("stderr = %q, want it to contain %q", got.stderr, wantMsg)
		}
	})

	t.Run("directory containing only template.md and ADR-1.md fails with exit 3", func(t *testing.T) {
		root := writeDocs(t, map[string]string{
			"docdag.yaml":          "preset: adr\ndir: docs/adr\ntemplate: template.md\n",
			"docs/adr/template.md": "# Template\n",
			"docs/adr/ADR-1.md":    "# ADR 1\n",
		})
		t.Chdir(root)

		got := run(t, "validate")

		assertExit(t, got, 3)
		if !strings.Contains(got.stderr, "matched 0 of 2 Markdown files") {
			t.Errorf("stderr = %q, want matched 0 of 2 Markdown files", got.stderr)
		}
	})

	t.Run("directory with valid ADR, ADR-1.md and template.md warns for ADR-1.md only", func(t *testing.T) {
		root := writeDocs(t, map[string]string{
			"docdag.yaml":            "preset: adr\ntemplate: template.md\n",
			"docs/adr/template.md":   "# Template\n",
			"docs/adr/ADR-1.md":      "# ADR 1\n",
			"docs/adr/0001-valid.md": "---\ntitle: Valid\nstatus: accepted\ndate: 2025-01-01\n---\n\n# Valid\n",
		})
		t.Chdir(root)

		got := run(t, "validate")

		assertExit(t, got, 0)
		findings := findingLines(got.stdout)
		foundUnmanaged := false
		for _, f := range findings {
			if strings.Contains(f, "template.md") {
				t.Errorf("unexpected finding for template.md: %q", f)
			}
			if strings.Contains(f, "ADR-1.md") && strings.Contains(f, "WARN unmanaged_file") {
				foundUnmanaged = true
			}
		}
		if !foundUnmanaged {
			t.Errorf("findings = %v, want WARN unmanaged_file for ADR-1.md", findings)
		}
		if !strings.Contains(got.stdout, "docs/adr/ADR-1.md:1: WARN unmanaged_file:") {
			t.Errorf("stdout = %q, want finding at docs/adr/ADR-1.md:1:", got.stdout)
		}
	})

	t.Run("template.md is exempt by default without template in config", func(t *testing.T) {
		root := writeDocs(t, map[string]string{
			"docdag.yaml":            "preset: adr\n",
			"docs/adr/template.md":   "# Template\n",
			"docs/adr/Template.md":   "# Capitalized Template\n",
			"docs/adr/stray.md":      "# Stray\n",
			"docs/adr/0001-valid.md": "---\ntitle: Valid\nstatus: accepted\ndate: 2025-01-01\n---\n\n# Valid\n",
		})
		t.Chdir(root)

		got := run(t, "validate")

		assertExit(t, got, 0)
		if !strings.Contains(got.stdout, "docs/adr/stray.md:1: WARN unmanaged_file:") {
			t.Errorf("stdout = %q, want finding for docs/adr/stray.md", got.stdout)
		}
		if strings.Contains(strings.ToLower(got.stdout), "template.md:1: warn") {
			t.Errorf("stdout = %q, template.md should be exempt", got.stdout)
		}
	})
}

func TestValidateSectionsFixture(t *testing.T) {
	dir := fixture(t, "sections")

	got := run(t, "validate", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

	assertExit(t, got, 1)
	assertPrefixes(t, "findings", findingLines(got.stdout), []string{
		"0002-bad.md:6: ERROR missing_section 0002:",
		"0002-bad.md:13: ERROR section_order 0002:",
	})
	detail := strings.Join(findingLines(got.stdout), "\n")
	if strings.Contains(detail, "0001-good.md") {
		t.Errorf("findings = %q, want no findings on 0001-good.md", detail)
	}
	if !strings.Contains(detail, `missing required section "Consequences"`) {
		t.Errorf("findings = %q, want missing Consequences", detail)
	}
	if !strings.Contains(detail, `section "Context" is out of order`) {
		t.Errorf("findings = %q, want Context out of order", detail)
	}

	t.Run("JSON report includes sections findings", func(t *testing.T) {
		gotJSON := run(t, "validate", "--format", "json", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))
		assertExit(t, gotJSON, 1)
		report := decodeJSON[render.Report](t, gotJSON.stdout)
		if len(report.Findings) != 2 {
			t.Fatalf("findings = %+v, want 2", report.Findings)
		}
		if report.Findings[0].Rule != model.RuleMissingSection || report.Findings[0].ID != "0002" {
			t.Errorf("first finding = %+v, want RuleMissingSection for 0002", report.Findings[0])
		}
		if report.Findings[1].Rule != model.RuleSectionOrder || report.Findings[1].ID != "0002" {
			t.Errorf("second finding = %+v, want RuleSectionOrder for 0002", report.Findings[1])
		}
	})
}

func TestValidateUnmentionedEdgeTouching(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"0001-base.md":      "---\ntitle: Base\nstatus: superseded\ndate: 2025-01-01\n---\n\n# Base\n",
		"0002-new.md":       "---\ntitle: New\nstatus: accepted\nsupersedes: [\"0001\"]\ndate: 2025-01-02\n---\n\n# New\n\nNo citation.\n",
		"0003-unrelated.md": "---\ntitle: Unrelated\nstatus: accepted\ndate: 2025-01-03\n---\n\n# Unrelated\n",
		"docdag.yaml": `edges:
  - name: supersedes
    key: supersedes
    acyclic: true
    direction: forward
    require_mention: warn
`,
	})
	cfgPath := filepath.Join(dir, "docdag.yaml")

	t.Run("untouched document filters out the finding", func(t *testing.T) {
		got := run(t, "validate", "--dir", dir, "--config", cfgPath, "--touching", filepath.Join(dir, "0003-unrelated.md"))
		assertExit(t, got, 0)
		assertPrefixes(t, "findings", findingLines(got.stdout), nil)
		if !strings.Contains(got.stderr, "(1 finding hidden)") {
			t.Errorf("stderr = %q, want 1 finding hidden", got.stderr)
		}
	})

	t.Run("touched document keeps the finding", func(t *testing.T) {
		got := run(t, "validate", "--dir", dir, "--config", cfgPath, "--touching", filepath.Join(dir, "0002-new.md"))
		assertExit(t, got, 0)
		assertPrefixes(t, "findings", findingLines(got.stdout), []string{"0002-new.md:4: WARN unmentioned_edge 0002:"})
	})
}

func TestValidateRetractsCorrectsFrozenRecord(t *testing.T) {
	doc0001 := "---\ntitle: Bulk update\nstatus: accepted\nsupersedes:\n  - \"0002\"\ndate: 2025-02-01\n---\n\n# Bulk update\n\nSupersedes [[0002]].\n"
	doc0002Old := "---\ntitle: Original still wanted\nstatus: superseded\ndate: 2025-01-01\n---\n\n# Original\n\nSuperseded by [[0001]].\n"
	doc0002Restored := "---\ntitle: Original still wanted\nstatus: accepted\ndate: 2025-01-01\n---\n\n# Original\n\nSuperseded by [[0001]].\n\nRetracted by 0003; still in force.\n"
	doc0003Retract := "---\ntitle: Retract accidental supersession of 0002\nstatus: accepted\ndate: 2025-03-01\nretracts:\n  - from: \"0001\"\n    edge: supersedes\n    to: \"0002\"\n---\n\n# Retract accidental supersession\n\nRetracts [[0001]] -> [[0002]].\n"

	t.Run("without retraction, restoring 0002 fails validation", func(t *testing.T) {
		dir := gitRepo(t, map[string]string{
			"docs/adr/0001-bulk.md":     doc0001,
			"docs/adr/0002-original.md": doc0002Old,
		})
		t.Chdir(dir)
		if err := os.WriteFile(filepath.Join(dir, "docs", "adr", "0002-original.md"), []byte(doc0002Restored), 0o600); err != nil {
			t.Fatalf("write 0002: %v", err)
		}

		got := run(t, "validate", "--immutable-since", "HEAD")
		assertExit(t, got, 1)
		if !strings.Contains(got.stdout, "status_drift") {
			t.Errorf("stdout = %q, want status_drift without 0003", got.stdout)
		}
	})

	t.Run("with 0003 retracts, validate --immutable-since passes, resolve answers self, and query --binding includes 0002", func(t *testing.T) {
		dir := gitRepo(t, map[string]string{
			"docs/adr/0001-bulk.md":     doc0001,
			"docs/adr/0002-original.md": doc0002Old,
		})
		t.Chdir(dir)
		if err := os.WriteFile(filepath.Join(dir, "docs", "adr", "0002-original.md"), []byte(doc0002Restored), 0o600); err != nil {
			t.Fatalf("write 0002: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "docs", "adr", "0003-retract.md"), []byte(doc0003Retract), 0o600); err != nil {
			t.Fatalf("write 0003: %v", err)
		}

		gotVal := run(t, "validate", "--immutable-since", "HEAD")
		assertExit(t, gotVal, 0)
		assertPrefixes(t, "findings", findingLines(gotVal.stdout), nil)

		gotRes := run(t, "resolve", "0002")
		assertExit(t, gotRes, 0)
		assertLines(t, "resolve", lines(gotRes.stdout), []string{"0002"})

		gotQuery := run(t, "query", "--binding")
		assertExit(t, gotQuery, 0)
		if !strings.Contains(gotQuery.stdout, "0002") {
			t.Errorf("query --binding = %q, want 0002 in binding set", gotQuery.stdout)
		}
	})
}

func TestValidateTouchingAllHiddenSuppressesAsOf(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"docdag.yaml":              "preset: spec\n",
		"spec/topics/evidence.md":  "---\ntitle: Evidence\nkind: topic\nid: topic/evidence\ndate: 2026-01-03\n---\n\n# Evidence\n",
		"spec/pm/pm-0001.md":       "---\ntitle: Incident\nkind: pm\nstatus: published\ndate: 2026-02-14\n---\n\n# Incident\n",
		"spec/conform/uz-v-001.md": "---\ntitle: Test 001\nkind: conform\nid: conform/uz-v-001\nenforces:\n  - UZ-V-001\ndate: 2026-02-01\ntest: test.sh\n---\n\n# Test 001\n",
		"spec/clauses/UZ-V-001.md": "---\ntitle: Clean clause\nkind: clause\nmodality: MUST\nstatus: accepted\nabout:\n  - topic/evidence\ncounterexample:\n  - pm-0001\ndate: 2026-01-05\n---\n\n# Clean clause\n",
		"spec/clauses/UZ-V-002.md": "---\ntitle: Broken clause\nkind: clause\nmodality: MUST\nstatus: accepted\nabout:\n  - topic/evidence\ncounterexample:\n  - pm-0001\ndate: 2026-01-05\n---\n\n# Broken clause\n",
	})
	t.Chdir(dir)

	got := run(t, "validate", "--touching", filepath.Join(dir, "spec", "clauses", "UZ-V-001.md"))
	assertExit(t, got, 1)
	if got.stdout != "" {
		t.Errorf("stdout = %q, want empty when every finding is hidden", got.stdout)
	}
	if !strings.Contains(got.stderr, "(1 finding hidden)") {
		t.Errorf("stderr = %q, want hidden finding count", got.stderr)
	}
}

func TestValidateIfManaged(t *testing.T) {
	t.Run("requires --touching", func(t *testing.T) {
		got := run(t, "validate", "--if-managed")
		assertExit(t, got, 2)
		if !strings.Contains(got.stderr, "--touching") {
			t.Errorf("stderr = %q, want usage message naming --touching", got.stderr)
		}
	})

	t.Run("managed file in adr corpus runs validation", func(t *testing.T) {
		dir := writeDocs(t, map[string]string{
			"docs/adr/0001-bad.md": "---\ntitle: Bad\nstatus: accepted\nsupersedes:\n  - 0099\ndate: 2025-01-02\n---\n\n# Bad\n",
		})
		t.Chdir(dir)

		got := run(t, "validate", "--touching", filepath.Join(dir, "docs", "adr", "0001-bad.md"), "--if-managed")
		assertExit(t, got, 1)
		assertPrefixes(t, "findings", findingLines(got.stdout), []string{"0001-bad.md:4: ERROR dangling_ref 0001:"})
	})

	t.Run("managed file under spec per-kind directory runs validation", func(t *testing.T) {
		dir := writeDocs(t, map[string]string{
			"docdag.yaml":              "preset: spec\n",
			"spec/clauses/UZ-V-001.md": "---\ntitle: Broken clause\nkind: clause\nmodality: MUST\nstatus: accepted\ndate: 2026-01-05\n---\n\n# Broken clause\n",
		})
		t.Chdir(dir)

		got := run(t, "validate", "--touching", filepath.Join("spec", "clauses", "UZ-V-001.md"), "--if-managed")
		assertExit(t, got, 1)
		if !strings.Contains(got.stdout, "ERROR orphan_must UZ-V-001:") {
			t.Errorf("stdout = %q, want orphan_must finding for UZ-V-001", got.stdout)
		}
	})

	t.Run("user-declared per-kind dir runs validation", func(t *testing.T) {
		cfg := `kinds:
  clause:
    dir: custom/clauses
    id: '^UZ-[A-Z]-\d{3}$'
    status_values: [proposed, accepted, superseded]
edges:
  - name: supersedes
    key: supersedes
    acyclic: true
    direction: forward
    from: [clause]
    to: [clause]
`
		dir := writeDocs(t, map[string]string{
			"docdag.yaml":                cfg,
			"custom/clauses/UZ-V-001.md": "---\ntitle: Broken\nkind: clause\nstatus: accepted\nsupersedes:\n  - UZ-V-999\n---\n\n# Broken\n",
		})
		t.Chdir(dir)

		got := run(t, "validate", "--touching", filepath.Join(dir, "custom", "clauses", "UZ-V-001.md"), "--if-managed")
		assertExit(t, got, 1)
		assertPrefixes(t, "findings", findingLines(got.stdout), []string{"UZ-V-001.md:5: ERROR dangling_ref UZ-V-001:"})
	})

	t.Run("unmanaged markdown exits 0 silently without parsing corpus", func(t *testing.T) {
		// Unreadable/failing corpus: an empty spec corpus (ErrEmptyCorpus) or
		// broken clause would fail if parse.Documents ran.
		for _, tc := range []struct {
			name   string
			files  map[string]string
			target string
		}{
			{
				name: "README outside spec corpus with empty corpus dirs",
				files: map[string]string{
					"docdag.yaml": "preset: spec\n",
					"README.md":   "# Readme\n",
				},
				target: "README.md",
			},
			{
				name: "README outside failing spec corpus",
				files: map[string]string{
					"docdag.yaml":              "preset: spec\n",
					"spec/clauses/UZ-V-001.md": "---\ntitle: Broken\nkind: clause\nmodality: MUST\nstatus: accepted\ndate: 2026-01-05\n---\n\n# Broken\n",
					"README.md":                "# Readme\n",
				},
				target: "README.md",
			},
			{
				name: "nested markdown under adr directory is not collected by non-recursive loader",
				files: map[string]string{
					"docs/adr/0001-bad.md":     "---\ntitle: Bad\nstatus: accepted\nsupersedes:\n  - 0099\ndate: 2025-01-02\n---\n\n# Bad\n",
					"docs/adr/sub/0002-sub.md": "---\ntitle: Sub\nstatus: accepted\n---\n\n# Sub\n",
				},
				target: filepath.Join("docs", "adr", "sub", "0002-sub.md"),
			},
			{
				name: "non-markdown file inside document directory is not collected",
				files: map[string]string{
					"docs/adr/0001-bad.md": "---\ntitle: Bad\nstatus: accepted\nsupersedes:\n  - 0099\ndate: 2025-01-02\n---\n\n# Bad\n",
					"docs/adr/notes.txt":   "plain text\n",
				},
				target: filepath.Join("docs", "adr", "notes.txt"),
			},
			{
				name: "README.md inside adr directory is exempt",
				files: map[string]string{
					"docs/adr/0001-bad.md": "---\ntitle: Bad\nstatus: accepted\nsupersedes:\n  - 0099\ndate: 2025-01-02\n---\n\n# Bad\n",
					"docs/adr/README.md":   "# ADRs\n",
				},
				target: filepath.Join("docs", "adr", "README.md"),
			},
			{
				name: "configured template inside adr directory is exempt",
				files: map[string]string{
					"docdag.yaml":            "preset: adr\ndir: docs/adr\ntemplate: docs/adr/custom-tpl.md\n",
					"docs/adr/0001-bad.md":   "---\ntitle: Bad\nstatus: accepted\nsupersedes:\n  - 0099\ndate: 2025-01-02\n---\n\n# Bad\n",
					"docs/adr/custom-tpl.md": "# Template\n",
				},
				target: filepath.Join("docs", "adr", "custom-tpl.md"),
			},
			{
				name: "README.md inside spec kind directory is exempt",
				files: map[string]string{
					"docdag.yaml":              "preset: spec\n",
					"spec/clauses/UZ-V-001.md": "---\ntitle: Broken\nkind: clause\nmodality: MUST\nstatus: accepted\ndate: 2026-01-05\n---\n\n# Broken\n",
					"spec/clauses/README.md":   "# Clauses\n",
				},
				target: filepath.Join("spec", "clauses", "README.md"),
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := writeDocs(t, tc.files)
				t.Chdir(dir)

				got := run(t, "validate", "--touching", tc.target, "--if-managed")
				assertExit(t, got, 0)
				if got.stdout != "" || got.stderr != "" {
					t.Errorf("got stdout=%q stderr=%q, want complete silence", got.stdout, got.stderr)
				}
			})
		}
	})

	t.Run("no corpus at all exits 0 silently", func(t *testing.T) {
		dir := writeDocs(t, map[string]string{
			"README.md": "# No corpus here\n",
		})
		t.Chdir(dir)

		got := run(t, "validate", "--touching", filepath.Join(dir, "README.md"), "--if-managed")
		assertExit(t, got, 0)
		if got.stdout != "" || got.stderr != "" {
			t.Errorf("got stdout=%q stderr=%q, want complete silence", got.stdout, got.stderr)
		}
	})

	t.Run("broken docdag.yaml still fails", func(t *testing.T) {
		dir := writeDocs(t, map[string]string{
			"docdag.yaml": "edges: 3\n",
			"README.md":   "# Readme\n",
		})
		t.Chdir(dir)

		got := run(t, "validate", "--touching", "README.md", "--if-managed")
		assertExit(t, got, 3)
		if got.stderr == "" {
			t.Errorf("stderr is empty, want configuration error")
		}
	})

	t.Run("parent directory config, --config, --dir, and paths with spaces", func(t *testing.T) {
		dir := writeDocs(t, map[string]string{
			"docdag.yaml":                           "preset: spec\n",
			"spec/clauses/clause with spaces.md":    "---\ntitle: Broken\nid: UZ-V-001\nkind: clause\nmodality: MUST\nstatus: accepted\ndate: 2026-01-05\n---\n\n# Broken\n",
			"sub dir/notes.md":                      "# Notes\n",
			"other dir/0001-bad-decision-record.md": "---\ntitle: Bad\nstatus: accepted\nsupersedes:\n  - 0099\ndate: 2025-01-02\n---\n\n# Bad\n",
		})
		t.Chdir(filepath.Join(dir, "sub dir"))

		gotManaged := run(t, "validate",
			"--config", filepath.Join("..", "docdag.yaml"),
			"--touching", filepath.Join(dir, "spec", "clauses", "clause with spaces.md"),
			"--if-managed")
		assertExit(t, gotManaged, 1)
		if !strings.Contains(gotManaged.stdout, "ERROR") {
			t.Errorf("stdout = %q, want validation error for managed file with spaces", gotManaged.stdout)
		}

		gotUnmanaged := run(t, "validate",
			"--config", filepath.Join("..", "docdag.yaml"),
			"--touching", "notes.md",
			"--if-managed")
		assertExit(t, gotUnmanaged, 0)
		if gotUnmanaged.stdout != "" || gotUnmanaged.stderr != "" {
			t.Errorf("got stdout=%q stderr=%q, want silence", gotUnmanaged.stdout, gotUnmanaged.stderr)
		}

		adrCfg := filepath.Join(dir, "adr.yaml")
		if err := os.WriteFile(adrCfg, []byte("preset: adr\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gotAdrDir := run(t, "validate",
			"--config", adrCfg,
			"--dir", filepath.Join(dir, "other dir"),
			"--touching", filepath.Join(dir, "other dir", "0001-bad-decision-record.md"),
			"--if-managed")
		assertExit(t, gotAdrDir, 1)
		if !strings.Contains(gotAdrDir.stdout, "ERROR dangling_ref") {
			t.Errorf("stdout = %q, want dangling_ref with --dir override", gotAdrDir.stdout)
		}
	})
}

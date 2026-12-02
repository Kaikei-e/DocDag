package vcs

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// testRepo builds a git repository holding files, committed as one revision.
// Identity comes from flags so the suite runs on a machine without a git
// identity, such as a fresh CI runner.
func testRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	dir := t.TempDir()
	testGit(t, dir, "init", "--quiet")
	testWrite(t, dir, files)
	testGit(t, dir, "add", "-A")
	testCommit(t, dir, "the first revision")
	return dir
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

func testCommit(t *testing.T, dir, message string) {
	t.Helper()
	testGit(t, dir,
		"-c", "user.name=DocDag Test",
		"-c", "user.email=test@example.test",
		"-c", "commit.gpgsign=false",
		"commit", "--quiet", "-m", message)
}

func testWrite(t *testing.T, dir string, files map[string]string) {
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

func TestOpen(t *testing.T) {
	dir := testRepo(t, map[string]string{"docs/adr/0001-a-decision.md": "# A decision\n"})

	t.Run("a subdirectory finds the working tree root", func(t *testing.T) {
		repo, err := Open(filepath.Join(dir, "docs", "adr"))
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		want, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatalf("EvalSymlinks: %v", err)
		}
		got, err := filepath.EvalSymlinks(repo.Root())
		if err != nil {
			t.Fatalf("EvalSymlinks: %v", err)
		}
		if got != want {
			t.Errorf("Root = %q, want %q", got, want)
		}
	})

	t.Run("a directory outside a repository is an error", func(t *testing.T) {
		if _, err := Open(t.TempDir()); err == nil {
			t.Fatal("Open succeeded outside a repository, want an error")
		}
	})
}

func TestRepoMergeBase(t *testing.T) {
	dir := testRepo(t, map[string]string{"docs/adr/0001-a-decision.md": "# A decision\n"})
	repo, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	head := strings.TrimSpace(testGit(t, dir, "rev-parse", "HEAD"))

	t.Run("a revision that is an ancestor is its own merge base", func(t *testing.T) {
		testWrite(t, dir, map[string]string{"docs/adr/0002-another.md": "# Another\n"})
		testGit(t, dir, "add", "-A")
		testCommit(t, dir, "the second revision")

		if got := repo.MergeBase(head); got != head {
			t.Fatalf("MergeBase = %q, want %q", got, head)
		}
	})

	t.Run("a revision git cannot resolve comes back unchanged", func(t *testing.T) {
		if got := repo.MergeBase("no-such-revision"); got != "no-such-revision" {
			t.Fatalf("MergeBase = %q, want the revision as given", got)
		}
	})
}

func TestRepoChanges(t *testing.T) {
	dir := testRepo(t, map[string]string{
		"docs/adr/0001-a-decision.md": "# A decision\n",
		"docs/adr/0002-another.md":    "# Another\n",
		"README.md":                   "# Readme\n",
	})
	repo, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	head := strings.TrimSpace(testGit(t, dir, "rev-parse", "HEAD"))

	testWrite(t, dir, map[string]string{
		"docs/adr/0001-a-decision.md": "# A decision\n\nMore.\n",
		"README.md":                   "# Readme\n\nMore.\n",
	})
	if err := os.Remove(filepath.Join(dir, "docs", "adr", "0002-another.md")); err != nil {
		t.Fatalf("remove: %v", err)
	}

	t.Run("the working tree is compared against the revision", func(t *testing.T) {
		got, err := repo.Changes(head, filepath.Join(dir, "docs", "adr"))
		if err != nil {
			t.Fatalf("Changes: %v", err)
		}
		want := []Change{
			{Status: 'M', Path: "docs/adr/0001-a-decision.md"},
			{Status: 'D', Path: "docs/adr/0002-another.md"},
		}
		slices.SortFunc(got, func(a, b Change) int { return strings.Compare(a.Path, b.Path) })
		if !slices.Equal(got, want) {
			t.Fatalf("Changes = %+v, want %+v", got, want)
		}
	})

	t.Run("an untracked file is listed on its own", func(t *testing.T) {
		testWrite(t, dir, map[string]string{"docs/adr/0003-new.md": "# New\n"})

		got, err := repo.Untracked(filepath.Join(dir, "docs", "adr"))
		if err != nil {
			t.Fatalf("Untracked: %v", err)
		}
		if !slices.Equal(got, []string{"docs/adr/0003-new.md"}) {
			t.Fatalf("Untracked = %v, want the new document", got)
		}
	})
}

func TestRepoLastChanged(t *testing.T) {
	dir := testRepo(t, map[string]string{
		"docs/adr/0001-a-decision.md": "# A decision\n",
		"docs/adr/0002-another.md":    "# Another\n",
		"README.md":                   "# Readme\n",
	})
	repo, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	first := testCommittedDay(t, dir, "HEAD")
	// A second commit touching one of the two documents, dated later than the
	// first whatever day the suite runs on, so the walk has two days to choose
	// between for that path and one for the other.
	testWrite(t, dir, map[string]string{"docs/adr/0001-a-decision.md": "# A decision\n\nMore.\n"})
	testGit(t, dir, "add", "-A")
	testCommitAt(t, dir, "the second revision", "2099-01-02T12:00:00+00:00")

	t.Run("each file reports the day it last changed", func(t *testing.T) {
		got, err := repo.LastChanged(filepath.Join(dir, "docs", "adr"))
		if err != nil {
			t.Fatalf("LastChanged: %v", err)
		}
		want := map[string]string{
			"docs/adr/0001-a-decision.md": "2099-01-02",
			"docs/adr/0002-another.md":    first,
		}
		if !maps.Equal(got, want) {
			t.Fatalf("LastChanged = %v, want %v", got, want)
		}
	})

	t.Run("a directory nobody asked about is left out", func(t *testing.T) {
		got, err := repo.LastChanged(filepath.Join(dir, "docs", "adr"))
		if err != nil {
			t.Fatalf("LastChanged: %v", err)
		}
		if _, listed := got["README.md"]; listed {
			t.Fatalf("LastChanged = %v, want the pathspec to hold it to the documents", got)
		}
	})

	t.Run("naming no directory asks about the whole tree", func(t *testing.T) {
		got, err := repo.LastChanged()
		if err != nil {
			t.Fatalf("LastChanged: %v", err)
		}
		if got["README.md"] != first {
			t.Fatalf("LastChanged = %v, want the README dated too", got)
		}
	})

	t.Run("a path outside the tree is an error rather than an empty answer", func(t *testing.T) {
		if _, err := repo.LastChanged(t.TempDir()); err == nil {
			t.Fatal("LastChanged succeeded outside the working tree, want an error")
		}
	})
}

func TestRepoRel(t *testing.T) {
	dir := testRepo(t, map[string]string{"docs/adr/0001-a-decision.md": "# A decision\n"})
	repo, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	t.Run("a file is named the way git names it", func(t *testing.T) {
		got, err := repo.Rel(filepath.Join(dir, "docs", "adr", "0001-a-decision.md"))
		if err != nil {
			t.Fatalf("Rel: %v", err)
		}
		if got != "docs/adr/0001-a-decision.md" {
			t.Fatalf("Rel = %q, want the repository-relative slash-separated path", got)
		}
	})

	t.Run("the working tree root is the current directory", func(t *testing.T) {
		got, err := repo.Rel(dir)
		if err != nil {
			t.Fatalf("Rel: %v", err)
		}
		if got != "." {
			t.Fatalf("Rel = %q, want .", got)
		}
	})
}

// TestRepoRelThroughALinkedRoot pins what happens when the root git reports and
// the path the caller names are two spellings of the same place: git resolves
// the root it prints, macOS puts every temporary directory under /var, a
// symlink to /private/var, and Windows hands out 8.3 short names like RUNNER~1
// for runneradmin. A directory that is not on disk is the case that used to
// escape the repository, because there was nothing there to resolve.
func TestRepoRelThroughALinkedRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need a privilege on Windows")
	}
	real := testRepo(t, map[string]string{
		"spec/clauses/UZ-V-001.md": "# A clause\n",
	})
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	repo, err := Open(link)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	head := strings.TrimSpace(testGit(t, real, "rev-parse", "HEAD"))

	t.Run("a directory that is not on disk is still named relative to the root", func(t *testing.T) {
		got, err := repo.Rel(filepath.Join(link, "spec", "measures"))
		if err != nil {
			t.Fatalf("Rel: %v", err)
		}
		if got != "spec/measures" {
			t.Fatalf("Rel = %q, want spec/measures rather than a path leaving the repository", got)
		}
	})

	t.Run("a file that is on disk is named the same way", func(t *testing.T) {
		got, err := repo.Rel(filepath.Join(link, "spec", "clauses", "UZ-V-001.md"))
		if err != nil {
			t.Fatalf("Rel: %v", err)
		}
		if got != "spec/clauses/UZ-V-001.md" {
			t.Fatalf("Rel = %q, want the repository-relative slash-separated path", got)
		}
	})

	t.Run("a kind the revision predates checks out as an empty directory", func(t *testing.T) {
		tree, err := repo.Checkout(head, map[string]string{
			"clause":  filepath.Join(link, "spec", "clauses"),
			"measure": filepath.Join(link, "spec", "measures"),
		})
		if err != nil {
			t.Fatalf("Checkout: %v", err)
		}
		defer func() {
			if err := tree.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
		}()

		for name, want := range map[string]string{"clause": "spec/clauses", "measure": "spec/measures"} {
			rel, err := filepath.Rel(tree.Root(), tree.Dirs()[name])
			if err != nil || filepath.ToSlash(rel) != want {
				t.Errorf("%s dir = %q under %q, want %s", name, tree.Dirs()[name], tree.Root(), want)
			}
		}
	})
}

// testCommitAt commits with the dates pinned, so a test can say which day a
// file changed on whatever day it runs. Git reads them from the environment:
// there is no configuration key for a commit's date.
func testCommitAt(t *testing.T, dir, message, date string) {
	t.Helper()
	cmd := exec.Command("git", "-C", dir,
		"-c", "user.name=DocDag Test",
		"-c", "user.email=test@example.test",
		"-c", "commit.gpgsign=false",
		"commit", "--quiet", "-m", message)
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+filepath.Join(dir, "nonexistent-gitconfig"),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_DATE="+date,
		"GIT_COMMITTER_DATE="+date,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v: %s", err, out)
	}
}

func testCommittedDay(t *testing.T, dir, rev string) string {
	t.Helper()
	return strings.TrimSpace(testGit(t, dir, "show", "-s", "--format=%cs", rev))
}

func TestRepoFile(t *testing.T) {
	dir := testRepo(t, map[string]string{"docs/adr/0001-a-decision.md": "# A decision\n"})
	repo, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	head := strings.TrimSpace(testGit(t, dir, "rev-parse", "HEAD"))

	t.Run("the committed contents come back", func(t *testing.T) {
		testWrite(t, dir, map[string]string{"docs/adr/0001-a-decision.md": "# Rewritten\n"})

		got, err := repo.File(head, "docs/adr/0001-a-decision.md")
		if err != nil {
			t.Fatalf("File: %v", err)
		}
		if string(got) != "# A decision\n" {
			t.Fatalf("File = %q, want the committed contents", got)
		}
	})

	t.Run("a path the revision does not hold is an error", func(t *testing.T) {
		if _, err := repo.File(head, "docs/adr/0009-absent.md"); err == nil {
			t.Fatal("File succeeded for an absent path, want an error")
		}
	})
}

func TestRepoFileAt(t *testing.T) {
	dir := testRepo(t, map[string]string{
		"docdag.yaml":                 "preset: adr\n",
		"docs/adr/0001-a-decision.md": "# A decision\n",
	})
	repo, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	head := strings.TrimSpace(testGit(t, dir, "rev-parse", "HEAD"))

	t.Run("a present file returns its contents and ok=true", func(t *testing.T) {
		testWrite(t, dir, map[string]string{"docdag.yaml": "preset: custom\n"})

		got, ok, err := repo.FileAt(head, "docdag.yaml")
		if err != nil {
			t.Fatalf("FileAt: %v", err)
		}
		if !ok {
			t.Fatal("FileAt ok = false, want true")
		}
		if string(got) != "preset: adr\n" {
			t.Fatalf("FileAt = %q, want committed contents", got)
		}
	})

	t.Run("an absent path returns ok=false with no error", func(t *testing.T) {
		got, ok, err := repo.FileAt(head, "missing.yaml")
		if err != nil {
			t.Fatalf("FileAt: %v", err)
		}
		if ok {
			t.Fatalf("FileAt ok = true (%q), want false", got)
		}
	})

	t.Run("a directory path returns ok=false with no error", func(t *testing.T) {
		got, ok, err := repo.FileAt(head, "docs")
		if err != nil {
			t.Fatalf("FileAt: %v", err)
		}
		if ok {
			t.Fatalf("FileAt ok = true (%q), want false for a directory", got)
		}
	})

	t.Run("an unknown revision is an error", func(t *testing.T) {
		if _, ok, err := repo.FileAt("no-such-revision", "docdag.yaml"); err == nil || ok {
			t.Fatalf("FileAt = (ok=%v, err=%v), want error and ok=false", ok, err)
		}
	})
}

func TestRepoFiles(t *testing.T) {
	dir := testRepo(t, map[string]string{
		"docs/adr/0001-a-decision.md":     "# A decision\n",
		"docs/adr/notes/0002-a-nested.md": "# Nested\n",
		"elsewhere/0003-another.md":       "# Elsewhere\n",
	})
	repo, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	head := strings.TrimSpace(testGit(t, dir, "rev-parse", "HEAD"))

	t.Run("the revision's own files come back", func(t *testing.T) {
		// The working tree gains a file the revision does not hold, which is
		// exactly what a comparison against a revision must not see.
		testWrite(t, dir, map[string]string{"docs/adr/0004-later.md": "# Later\n"})

		got, err := repo.Files(head, filepath.Join(dir, "docs", "adr"))
		if err != nil {
			t.Fatalf("Files: %v", err)
		}

		want := []string{"docs/adr/0001-a-decision.md", "docs/adr/notes/0002-a-nested.md"}
		if !slices.Equal(got, want) {
			t.Errorf("Files = %v, want %v", got, want)
		}
	})

	t.Run("a directory outside the working tree is an error", func(t *testing.T) {
		if _, err := repo.Files(head, filepath.Join(t.TempDir(), "elsewhere")); err == nil {
			t.Fatal("Files succeeded outside the working tree, want an error")
		}
	})
}

func TestRepoCommitterDate(t *testing.T) {
	dir := testRepo(t, map[string]string{"docs/adr/0001-a-decision.md": "# A decision\n"})
	repo, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	t.Run("the day a revision was committed on", func(t *testing.T) {
		got, err := repo.CommitterDate("HEAD")
		if err != nil {
			t.Fatalf("CommitterDate: %v", err)
		}

		want := strings.TrimSpace(testGit(t, dir, "log", "-1", "--format=%cs"))
		if got != want {
			t.Errorf("CommitterDate = %q, want %q", got, want)
		}
	})

	t.Run("a revision git cannot resolve is an error", func(t *testing.T) {
		if _, err := repo.CommitterDate("no-such-revision"); err == nil {
			t.Fatal("CommitterDate succeeded on a revision that does not exist, want an error")
		}
	})
}

func TestRepoCheckout(t *testing.T) {
	dir := testRepo(t, map[string]string{
		"spec/clauses/UZ-V-001.md": "# A clause\n",
		"spec/conform/uz-v-001.md": "# A test\n",
	})
	repo, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	head := strings.TrimSpace(testGit(t, dir, "rev-parse", "HEAD"))

	t.Run("every directory the caller named comes back, with the revision's files in it", func(t *testing.T) {
		// The working tree gains a document the revision does not hold: a
		// checkout is what the revision says, not what the disk says.
		testWrite(t, dir, map[string]string{"spec/clauses/UZ-V-002.md": "# A later clause\n"})

		tree, err := repo.Checkout(head, map[string]string{
			"clause":  filepath.Join(dir, "spec", "clauses"),
			"conform": filepath.Join(dir, "spec", "conform"),
			// A kind the revision predates: the directory is there and empty,
			// so the corpus of that revision simply holds none of them.
			"measure": filepath.Join(dir, "spec", "measures"),
		})
		if err != nil {
			t.Fatalf("Checkout: %v", err)
		}
		defer func() {
			if err := tree.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
		}()

		if got := slices.Sorted(maps.Keys(tree.Dirs())); !slices.Equal(got, []string{"clause", "conform", "measure"}) {
			t.Fatalf("Dirs = %v, want one entry per directory asked for", got)
		}
		for name, want := range map[string][]string{
			"clause":  {"UZ-V-001.md"},
			"conform": {"uz-v-001.md"},
			"measure": nil,
		} {
			entries, err := os.ReadDir(tree.Dirs()[name])
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			got := make([]string, 0, len(entries))
			for _, entry := range entries {
				got = append(got, entry.Name())
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s holds %v, want %v", name, got, want)
			}
		}
		// The layout below the root is the repository's own, so a report about
		// the revision names paths a reader can find in it.
		if rel, err := filepath.Rel(tree.Root(), tree.Dirs()["clause"]); err != nil || filepath.ToSlash(rel) != "spec/clauses" {
			t.Errorf("clause dir = %q under %q, want the repository's own layout", tree.Dirs()["clause"], tree.Root())
		}
	})

	t.Run("closing removes the tree", func(t *testing.T) {
		tree, err := repo.Checkout(head, map[string]string{"": filepath.Join(dir, "spec", "clauses")})
		if err != nil {
			t.Fatalf("Checkout: %v", err)
		}
		root := tree.Root()

		if err := tree.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}

		if _, err := os.Stat(root); !os.IsNotExist(err) {
			t.Errorf("stat %s = %v, want the tree removed", root, err)
		}
	})

	t.Run("a revision git cannot resolve is an error", func(t *testing.T) {
		if _, err := repo.Checkout("no-such-revision", map[string]string{"": filepath.Join(dir, "spec", "clauses")}); err == nil {
			t.Fatal("Checkout succeeded on a revision that does not exist, want an error")
		}
	})

	t.Run("identical contents in two files are both materialized", func(t *testing.T) {
		same := "# Identical\n\nShared body.\n"
		d := testRepo(t, map[string]string{
			"docs/a/first.md":  same,
			"docs/b/second.md": same,
		})
		r, err := Open(d)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		tree, err := r.Checkout("HEAD", map[string]string{
			"a": filepath.Join(d, "docs", "a"),
			"b": filepath.Join(d, "docs", "b"),
		})
		if err != nil {
			t.Fatalf("Checkout: %v", err)
		}
		defer func() { _ = tree.Close() }()

		for _, rel := range []string{"docs/a/first.md", "docs/b/second.md"} {
			got, err := os.ReadFile(filepath.Join(tree.Root(), filepath.FromSlash(rel)))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if string(got) != same {
				t.Errorf("%s = %q, want %q", rel, got, same)
			}
		}
	})

	t.Run("file names with spaces and non-ASCII are preserved", func(t *testing.T) {
		files := map[string]string{
			"docs/adr/0001 with spaces.md":  "# Spaces\n",
			"docs/adr/0002-日本語ファイル.md":      "# Japanese\n",
			"docs/adr/sub dir/0003-café.md": "# Cafe\n",
		}
		d := testRepo(t, files)
		r, err := Open(d)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		tree, err := r.Checkout("HEAD", map[string]string{"adr": filepath.Join(d, "docs", "adr")})
		if err != nil {
			t.Fatalf("Checkout: %v", err)
		}
		defer func() { _ = tree.Close() }()

		for rel, want := range files {
			got, err := os.ReadFile(filepath.Join(tree.Root(), filepath.FromSlash(rel)))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if string(got) != want {
				t.Errorf("%s = %q, want %q", rel, got, want)
			}
		}
	})

	t.Run("symlinks are skipped", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlinks need a privilege on Windows")
		}
		d := t.TempDir()
		testGit(t, d, "init", "--quiet")
		testWrite(t, d, map[string]string{"docs/adr/0001-real.md": "# Real\n"})
		if err := os.Symlink("0001-real.md", filepath.Join(d, "docs", "adr", "0002-link.md")); err != nil {
			t.Skipf("symlink: %v", err)
		}
		testGit(t, d, "add", "-A")
		testCommit(t, d, "with symlink")

		r, err := Open(d)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		tree, err := r.Checkout("HEAD", map[string]string{"adr": filepath.Join(d, "docs", "adr")})
		if err != nil {
			t.Fatalf("Checkout: %v", err)
		}
		defer func() { _ = tree.Close() }()

		if _, err := os.Stat(filepath.Join(tree.Dirs()["adr"], "0001-real.md")); err != nil {
			t.Errorf("real file missing: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(tree.Dirs()["adr"], "0002-link.md")); !os.IsNotExist(err) {
			t.Errorf("symlink lstat = %v, want symlink skipped", err)
		}
	})

	t.Run("large corpus of 320 files checks out without pipe deadlock", func(t *testing.T) {
		files := make(map[string]string, 320)
		for i := range 320 {
			name := fmt.Sprintf("docs/adr/%04d-doc.md", i)
			files[name] = fmt.Sprintf("# Doc %04d\n\nContent %d\n", i, i)
		}
		d := testRepo(t, files)
		r, err := Open(d)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		tree, err := r.Checkout("HEAD", map[string]string{"adr": filepath.Join(d, "docs", "adr")})
		if err != nil {
			t.Fatalf("Checkout: %v", err)
		}
		defer func() { _ = tree.Close() }()

		entries, err := os.ReadDir(tree.Dirs()["adr"])
		if err != nil {
			t.Fatalf("ReadDir: %v", err)
		}
		if len(entries) != 320 {
			t.Fatalf("got %d files, want 320", len(entries))
		}
		for _, sample := range []int{0, 159, 319} {
			rel := fmt.Sprintf("docs/adr/%04d-doc.md", sample)
			got, err := os.ReadFile(filepath.Join(tree.Root(), filepath.FromSlash(rel)))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			if string(got) != files[rel] {
				t.Errorf("%s = %q, want %q", rel, got, files[rel])
			}
		}
	})
}

func TestParseLSTree(t *testing.T) {
	t.Run("rejects paths with dot-dot components", func(t *testing.T) {
		for _, bad := range []string{"../escape.md", "docs/../escape.md", "docs/..", ".."} {
			raw := []byte("100644 blob e69de29bb2d1d6434b8b29ae775ad8c2e48c5391\t" + bad + "\x00")
			if _, err := parseLSTree(raw); err == nil {
				t.Errorf("parseLSTree(%q) succeeded, want error", bad)
			}
		}
	})

	t.Run("skips symlinks and submodules while keeping blobs", func(t *testing.T) {
		raw := []byte(strings.Join([]string{
			"120000 blob aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\tdocs/link.md",
			"160000 commit bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\tdocs/submod",
			"040000 tree cccccccccccccccccccccccccccccccccccccccc\tdocs/subdir",
			"100644 blob dddddddddddddddddddddddddddddddddddddddd\tdocs/..literal.md",
		}, "\x00") + "\x00")
		got, err := parseLSTree(raw)
		if err != nil {
			t.Fatalf("parseLSTree: %v", err)
		}
		want := []blobEntry{{path: "docs/..literal.md", oid: "dddddddddddddddddddddddddddddddddddddddd"}}
		if !slices.Equal(got, want) {
			t.Fatalf("parseLSTree = %+v, want %+v", got, want)
		}
	})
}

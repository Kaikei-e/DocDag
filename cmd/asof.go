package cmd

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/graph"
	"github.com/Kaikei-e/DocDag/internal/parse"
	"github.com/Kaikei-e/DocDag/internal/vcs"
	"github.com/Kaikei-e/DocDag/model"
)

// The two time flags. They are independent: --as-of moves the day the corpus is
// asked about and --at moves the revision it is read from, which are the valid
// time and the transaction time of a temporal database. Asking for both is a
// bitemporal question — what the vault at that revision said was in force on
// that day — and neither one changes what the other means.
const (
	flagAsOf = "as-of"
	flagAt   = "at"
	// envAsOf is where --as-of falls back to, so a scheduled run can set the
	// day once for a whole pipeline. The flag wins wherever both are written.
	envAsOf = "DOCDAG_AS_OF"
)

// addAsOfFlag declares the day a command answers for. defaulted names where the
// day comes from when nobody writes one, because the two answers — the day HEAD
// was committed on, and today — are the difference between a gate and a query.
func addAsOfFlag(cmd *cobra.Command, defaulted string) {
	cmd.Flags().String(flagAsOf, "",
		"the day to answer for, as YYYY-MM-DD (default: "+defaulted+"; $"+envAsOf+" is read too)")
}

// addAtFlag declares the revision a command reads its documents from. It is
// read-only: it changes which documents are read, never what is written, so no
// command that writes declares it.
func addAtFlag(cmd *cobra.Command) {
	cmd.Flags().String(flagAt, "", "read every managed document from this revision instead of the working tree")
}

// asOfToday resolves the day a query is about: what the caller asked for, and
// today where they asked for nothing. A listing is a question about now, and
// answering it about the last commit would be a surprise.
func asOfToday(cmd *cobra.Command) (time.Time, error) {
	return asOfDate(cmd, time.Now)
}

// asOfCommitted resolves the day a check is about: what the caller asked for,
// and the committer date of --at <rev> (or HEAD) where they asked for nothing.
//
// A gate has to answer the same way for one commit however long afterwards it
// runs — a corpus that passed yesterday and fails today without a commit is a
// gate nobody can act on — and the committer date is the one day a repository
// carries that does not move. Detecting an expiry as it happens is a scheduled
// run with --as-of $(date -I), which says out loud that it asks about today.
func asOfCommitted(cmd *cobra.Command) (time.Time, error) {
	rev, err := revision(cmd)
	if err != nil {
		return time.Time{}, err
	}
	target := "HEAD"
	if rev != "" {
		target = rev
	}
	return asOfDate(cmd, func() time.Time { return committedDay(target) })
}

// asOfDate reads the day from the flag, then from the environment, and falls
// back to what the command means by "no opinion".
func asOfDate(cmd *cobra.Command, fallback func() time.Time) (time.Time, error) {
	written, err := cmd.Flags().GetString(flagAsOf)
	if err != nil {
		return time.Time{}, usageErr("%v", err)
	}
	source := "--" + flagAsOf
	if written == "" {
		written, source = os.Getenv(envAsOf), envAsOf
	}
	written = strings.TrimSpace(written)
	if written == "" {
		return fallback(), nil
	}
	day, err := time.Parse(config.AttrDateLayout, written)
	if err != nil {
		return time.Time{}, usageErr("%s %q is not a date as YYYY-MM-DD", source, written)
	}
	return day, nil
}

// committedDay reports the day rev was committed on. A corpus outside a
// repository, or a git that cannot answer, is not an error: there is no commit
// to pin the answer to, so the run is about today.
func committedDay(rev string) time.Time {
	root, err := os.Getwd()
	if err != nil {
		return time.Now()
	}
	repo, err := vcs.Open(root)
	if err != nil {
		return time.Now()
	}
	day, err := repo.CommitterDate(rev)
	if err != nil {
		return time.Now()
	}
	committed, err := time.Parse(config.AttrDateLayout, day)
	if err != nil {
		return time.Now()
	}
	return committed
}

// corpus is what a read-only command works on: the graph, the configuration it
// was read under, and the revision it was read from — empty for the working
// tree. Closing it releases the temporary tree --at materialized, which has to
// outlive the parse while CheckUnmanaged walks g.SourceDirs.
type corpus struct {
	graph *model.Graph
	cfg   config.Config
	at    string
	tree  *vcs.Tree
}

func (c *corpus) close() {
	if c != nil && c.tree != nil {
		_ = c.tree.Close()
	}
}

// loadCorpus resolves the configuration and reads the documents it describes,
// from the working tree or from the revision --at names.
func loadCorpus(cmd *cobra.Command) (*corpus, error) {
	rev, err := revision(cmd)
	if err != nil {
		return nil, err
	}
	if rev != "" {
		return loadRevisionCorpus(cmd, rev)
	}
	g, cfg, err := loadGraph(cmd)
	if err != nil {
		return nil, err
	}
	return &corpus{graph: g, cfg: cfg}, nil
}

// revision reads the --at flag, and reports none for a command that does not
// declare it.
func revision(cmd *cobra.Command) (string, error) {
	if cmd.Flags().Lookup(flagAt) == nil {
		return "", nil
	}
	rev, err := cmd.Flags().GetString(flagAt)
	if err != nil {
		return "", usageErr("%v", err)
	}
	return rev, nil
}

func loadRevisionCorpus(cmd *cobra.Command, rev string) (*corpus, error) {
	root, err := os.Getwd()
	if err != nil {
		return nil, ioErr(fmt.Errorf("working directory: %w", err))
	}
	cfgPath, err := cmd.Flags().GetString(flagConfig)
	if err != nil {
		return nil, usageErr("%v", err)
	}
	dirFlag, err := cmd.Flags().GetString(flagDir)
	if err != nil {
		return nil, usageErr("%v", err)
	}
	repo, err := vcs.Open(root)
	if err != nil {
		return nil, ioErr(fmt.Errorf("--%s: %w", flagAt, err))
	}
	var cfg config.Config
	if cfgPath != "" {
		cfg, err = effectiveConfig(cmd)
		if err != nil {
			return nil, err
		}
	} else {
		cfg, err = resolveConfigAt(cmd, repo, root, dirFlag, rev)
		if err != nil {
			return nil, err
		}
	}
	return checkoutCorpusAt(repo, cfg, rev)
}

func resolveConfigAt(cmd *cobra.Command, repo *vcs.Repo, root, dirFlag, rev string) (config.Config, error) {
	cfgRel, err := repo.Rel(filepath.Join(root, config.DefaultConfigFile))
	if err != nil {
		return config.Config{}, ioErr(fmt.Errorf("--%s: %w", flagAt, err))
	}
	src, found, err := repo.FileAt(rev, cfgRel)
	if err != nil {
		// Unknown revision: fall through to Checkout when working-tree config
		// resolves so --at and diff report the same revision-resolution error.
		if fallback, cfgErr := effectiveConfig(cmd); cfgErr == nil {
			return fallback, nil
		}
		return config.Config{}, ioErr(fmt.Errorf("--%s: %w", flagAt, err))
	}
	if !found {
		cfg, err := effectiveConfig(cmd)
		if err != nil {
			return config.Config{}, err
		}
		if cmd != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "note: %s not found at %s; using working-tree configuration\n", cfgRel, rev)
		}
		return cfg, nil
	}
	cfg, err := config.ResolveBytes(src, config.Options{
		Root:       root,
		Dir:        dirFlag,
		ConfigPath: rev + ":" + cfgRel,
	})
	if err != nil {
		return config.Config{}, ioErr(fmt.Errorf("resolve configuration: %w", err))
	}
	if !cfg.Multikind() && cfg.Dir == "" {
		dir, err := discoverDirAt(repo, rev, root, cfg.Normalizer())
		if err != nil {
			return config.Config{}, ioErr(fmt.Errorf("resolve configuration: %w", err))
		}
		cfg.Dir = dir
	}
	return cfg, nil
}

func discoverDirAt(repo *vcs.Repo, rev, root string, norm config.IDNormalizer) (string, error) {
	for _, candidate := range config.DiscoveryPaths() {
		dir := filepath.Join(root, filepath.FromSlash(candidate))
		scope, err := repo.Rel(dir)
		if err != nil {
			continue
		}
		files, err := repo.Files(rev, dir)
		if err != nil {
			return "", err
		}
		prefix := scope + "/"
		for _, f := range files {
			name, ok := strings.CutPrefix(f, prefix)
			if !ok || strings.Contains(name, "/") {
				continue
			}
			if norm.MatchesFilename(name) {
				return dir, nil
			}
		}
	}
	return "", fmt.Errorf("no well-known documents directory under %s at %s: %w", root, rev, model.ErrNoDocuments)
}

// loadCorpusAt reads every managed document from rev under a caller-supplied
// configuration (used by diff so both sides share the target configuration).
func loadCorpusAt(cfg config.Config, rev string) (*corpus, error) {
	root, err := os.Getwd()
	if err != nil {
		return nil, ioErr(fmt.Errorf("working directory: %w", err))
	}
	repo, err := vcs.Open(root)
	if err != nil {
		return nil, ioErr(fmt.Errorf("--%s: %w", flagAt, err))
	}
	return checkoutCorpusAt(repo, cfg, rev)
}

func checkoutCorpusAt(repo *vcs.Repo, cfg config.Config, rev string) (*corpus, error) {
	tree, err := repo.Checkout(rev, cfg.DocumentDirs())
	if err != nil {
		return nil, ioErr(fmt.Errorf("--%s: %w", flagAt, err))
	}
	rerooted := cfg.Reroot(tree.Dirs())
	docs, err := parse.Documents(rerooted)
	if err != nil {
		_ = tree.Close()
		return nil, ioErr(err)
	}
	// The tree holds the repository's own layout, so naming the files relative
	// to its root names them the way the revision holds them: a report about
	// v1.2.0 points at paths a reader finds in v1.2.0.
	parse.Localize(docs, tree.Root())
	g := graph.Build(docs, cfg)
	g.SourceRoot = tree.Root()
	g.SourceDirs = maps.Clone(tree.Dirs())
	if len(g.Nodes) == 0 {
		err := emptyCorpusErrAt(cfg, rerooted)
		_ = tree.Close()
		return nil, err
	}
	return &corpus{graph: g, cfg: cfg, at: rev, tree: tree}, nil
}

// emptyCorpusErrAt counts Markdown files in the checked-out revision tree
// while naming the configured directory, so --at never leaks working-tree counts
// or temporary checkout paths.
func emptyCorpusErrAt(cfg, rerooted config.Config) error {
	_, total := countMarkdownFiles(rerooted)
	return ioErr(fmt.Errorf("no documents found in %s (matched 0 of %d Markdown files); check dir: in docdag.yaml: %w",
		configuredDirs(cfg), total, model.ErrEmptyCorpus))
}

func configuredDirs(cfg config.Config) string {
	if !cfg.Multikind() {
		return cfg.Dir
	}
	dirs := make([]string, 0, len(cfg.Kinds))
	for _, name := range cfg.KindNames() {
		dirs = append(dirs, cfg.Kinds[name].Dir)
	}
	return strings.Join(dirs, ", ")
}

// reportedAsOf is the as-of day a text report carries, and the empty string
// where it carries none. Only a corpus whose kinds declare a period has an
// answer that depends on the day, and only there does a person reading the text
// report need to be told which day it was: everywhere else the line would be
// noise in front of a report that means the same on every day.
//
// The JSON reports carry it either way — a consumer that reads a field is not
// reading a line — which is where this deliberately departs from ADR-0005 D5.
func reportedAsOf(cfg config.Config, asOf time.Time) string {
	if !cfg.Periods() {
		return ""
	}
	return graph.AsOfDay(asOf)
}

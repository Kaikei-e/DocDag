// Package cmd wires the docdag CLI: a cobra command tree over the document
// graph. It is the only place that maps errors onto process exit codes.
package cmd

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/graph"
	"github.com/Kaikei-e/DocDag/internal/parse"
	"github.com/Kaikei-e/DocDag/model"
)

// Exit codes:
//
//	0 = success (warnings allowed)
//	1 = domain failure (validation errors, unknown reference, cycle)
//	2 = usage error (bad arguments or flags)
//	3 = I/O or configuration error
const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
	exitIO      = 3
)

// Global flag names and output formats.
const (
	flagDir         = "dir"
	flagConfig      = "config"
	flagFormat      = "format"
	flagIncludeRefs = "include-refs"

	formatText     = "text"
	formatJSON     = "json"
	formatGitHub   = "github"
	formatRDJSON   = "rdjson"
	formatMarkdown = "md"
	formatMermaid  = "mermaid"
	formatDOT      = "dot"
)

// cliError carries an exit code through cobra's RunE path. An empty msg means
// the command already printed its own diagnostics.
type cliError struct {
	code int
	msg  string
}

func (e *cliError) Error() string { return e.msg }

func domainErr(format string, a ...any) *cliError {
	return &cliError{code: exitFailure, msg: fmt.Sprintf(format, a...)}
}

func usageErr(format string, a ...any) *cliError {
	return &cliError{code: exitUsage, msg: fmt.Sprintf(format, a...)}
}

func ioErr(err error) *cliError {
	return &cliError{code: exitIO, msg: err.Error()}
}

// exitCode maps a RunE error onto a process exit code. Anything cobra itself
// produced (unknown flag, wrong argument count) is a usage error.
func exitCode(err error) int {
	if err == nil {
		return exitOK
	}
	var ce *cliError
	if errors.As(err, &ce) {
		return ce.code
	}
	return exitUsage
}

func validFormat(format string, allowed ...string) error {
	for _, a := range allowed {
		if format == a {
			return nil
		}
	}
	return usageErr("invalid --%s %q (allowed: %v)", flagFormat, format, allowed)
}

// outputFormat reads the output format and holds it to the set the calling
// command answers in.
func outputFormat(cmd *cobra.Command, allowed ...string) (string, error) {
	format, err := cmd.Flags().GetString(flagFormat)
	if err != nil {
		return "", usageErr("%v", err)
	}
	if err := validFormat(format, allowed...); err != nil {
		return "", err
	}
	return format, nil
}

// effectiveConfig resolves preset, config file and flags into one config.
func effectiveConfig(cmd *cobra.Command) (config.Config, error) {
	cfg, err := resolveEffectiveConfig(cmd)
	if err != nil {
		var ce *cliError
		if errors.As(err, &ce) {
			return config.Config{}, err
		}
		return config.Config{}, ioErr(err)
	}
	return cfg, nil
}

// resolveEffectiveConfig resolves preset, config file and flags into one
// config, preserving underlying configuration/discovery errors for callers that
// inspect sentinel errors such as model.ErrNoDocuments.
func resolveEffectiveConfig(cmd *cobra.Command) (config.Config, error) {
	dir, err := cmd.Flags().GetString(flagDir)
	if err != nil {
		return config.Config{}, usageErr("%v", err)
	}
	path, err := cmd.Flags().GetString(flagConfig)
	if err != nil {
		return config.Config{}, usageErr("%v", err)
	}
	root, err := os.Getwd()
	if err != nil {
		return config.Config{}, fmt.Errorf("working directory: %w", err)
	}
	cfg, err := config.Resolve(config.Options{Root: root, Dir: dir, ConfigPath: path})
	if err != nil {
		return config.Config{}, fmt.Errorf("resolve configuration: %w", err)
	}
	return cfg, nil
}

// loadGraph resolves the configuration, parses the documents directory and
// builds the two-layer graph.
func loadGraph(cmd *cobra.Command) (*model.Graph, config.Config, error) {
	cfg, err := effectiveConfig(cmd)
	if err != nil {
		return nil, config.Config{}, err
	}
	// A multi-kind corpus lives in one directory per kind, so the documents are
	// read kind by kind and merged; a single-kind one reads the one directory
	// it always did.
	docs, err := parse.Documents(cfg)
	if err != nil {
		return nil, cfg, ioErr(err)
	}
	root, err := os.Getwd()
	if err != nil {
		return nil, cfg, ioErr(fmt.Errorf("working directory: %w", err))
	}
	// Findings name files the way the caller would type them, not the way
	// discovery happened to spell them.
	parse.Localize(docs, root)
	g := graph.Build(docs, cfg)
	if (cmd == nil || cmd.Name() != "new") && len(g.Nodes) == 0 {
		return nil, cfg, emptyCorpusErr(cfg)
	}
	return g, cfg, nil
}

func countMarkdownFiles(cfg config.Config) (string, int) {
	if cfg.Multikind() {
		total := 0
		var dirs []string
		for _, name := range cfg.KindNames() {
			dir := cfg.Kinds[name].Dir
			dirs = append(dirs, dir)
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() && filepath.Ext(e.Name()) == ".md" {
					total++
				}
			}
		}
		return strings.Join(dirs, ", "), total
	}
	dir := cfg.Dir
	entries, err := os.ReadDir(dir)
	if err != nil {
		return dir, 0
	}
	total := 0
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".md" {
			total++
		}
	}
	return dir, total
}

func emptyCorpusErr(cfg config.Config) error {
	dir, total := countMarkdownFiles(cfg)
	return ioErr(fmt.Errorf("no documents found in %s (matched 0 of %d Markdown files); check dir: in docdag.yaml: %w",
		dir, total, model.ErrEmptyCorpus))
}

// requireSupersedes refuses the commands that are defined over the supersedes
// edge type when the configuration does not declare it. Walking an edge set
// that cannot exist would report every document as current, at exit 0.
func requireSupersedes(cfg config.Config) error {
	if _, ok := cfg.Edge(config.EdgeSupersedes); ok {
		return nil
	}
	return ioErr(fmt.Errorf("this command needs the %q edge type, which the configuration does not declare: %w",
		config.EdgeSupersedes, model.ErrInvalidConfig))
}

// normalize maps a raw reference onto a node identifier that exists.
func normalize(g *model.Graph, cfg config.Config, ref string) (model.ID, error) {
	id, ok := cfg.Normalizer().Normalize(ref)
	if ok {
		if _, exists := g.Node(id); exists {
			return id, nil
		}
	}
	if byPath, matched := resolveByPath(g, ref); matched {
		return byPath, nil
	}
	if ok {
		return "", domainErr("unknown document %s (run 'docdag query --binding --fields id,title' to list active documents)", id)
	}
	return "", domainErr("unrecognized reference %q (pass a document ID or managed file path; run 'docdag query --binding --fields id,title' to list active documents)", ref)
}

func resolveByPath(g *model.Graph, ref string) (model.ID, bool) {
	if strings.TrimSpace(ref) == "" {
		return "", false
	}
	cleanRef := filepath.ToSlash(filepath.Clean(ref))
	absRef := normalizeDir(ref)
	for _, id := range slices.Sorted(maps.Keys(g.Nodes)) {
		p := g.Nodes[id].Path
		if p == "" {
			continue
		}
		if filepath.ToSlash(filepath.Clean(p)) == cleanRef || normalizeDir(p) == absRef {
			return id, true
		}
	}
	return "", false
}

func unknownEdgeErr(cfg config.Config, edge string) error {
	names := make([]string, 0, len(cfg.Edges))
	for _, spec := range cfg.Edges {
		names = append(names, spec.Name)
	}
	slices.Sort(names)
	if len(names) == 0 {
		return usageErr("unknown edge type %q (no edges configured)", edge)
	}
	return usageErr("unknown edge type %q (allowed: %s)", edge, strings.Join(names, ", "))
}

// version is stamped by the release build via -ldflags "-X ...cmd.version=".
var version = "dev"

// newRootCmd builds a fresh command tree, so every test gets an isolated one.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "docdag",
		Short: "Extract, validate and query a typed graph of Markdown documents",
		Long: "docdag builds a typed directed graph from Markdown documents with YAML\n" +
			"frontmatter, enforces DAG invariants on it and answers graph queries.\n\n" +
			"Typical workflow:\n" +
			"  1. Orient on corpus & health:  docdag prime\n" +
			"  2. List active records:        docdag query --binding --fields id,title,status\n" +
			"  3. Read a record + neighbours: docdag context <ref>\n" +
			"  4. Follow supersession chains: docdag resolve <ref>\n" +
			"  5. Validate edited files:      docdag validate --touching <file>\n" +
			"  6. Create or compare records:  docdag new <title> / docdag diff <rev>",
		Example: "  docdag prime\n" +
			"  docdag query --binding --fields id,title,status\n" +
			"  docdag context 0001\n" +
			"  docdag resolve 0002\n" +
			"  docdag validate --touching docs/adr/0001.md\n" +
			"  docdag new \"Use connection pooling\" --supersedes 0001\n" +
			"  docdag diff main",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	// The command set is the contract; cobra's generated completion command is
	// not part of it.
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().String(flagDir, "", "documents directory (overrides config and discovery)")
	root.PersistentFlags().String(flagConfig, "", "path to docdag.yaml")
	root.PersistentFlags().String(flagFormat, formatText, "output format: text|json, plus github on diff, github|rdjson on validate and lint, and md on context")
	root.AddCommand(
		newValidateCmd(),
		newLintCmd(),
		newResolveCmd(),
		newQueryCmd(),
		newContextCmd(),
		newPrimeCmd(),
		newExportCmd(),
		newStatsCmd(),
		newDiffCmd(),
		newNewCmd(),
	)
	return root
}

// Execute runs the CLI and returns the process exit code.
func Execute() int {
	return executeWith(os.Args[1:], os.Stdout, os.Stderr)
}

// executeWith is Execute with injectable arguments and streams so the exit-code
// mapping is testable.
func executeWith(args []string, out, errW io.Writer) int {
	return executeWithInput(args, os.Stdin, out, errW)
}

func executeWithInput(args []string, in io.Reader, out, errW io.Writer) int {
	root := newRootCmd()
	// Register hook at execution time so newRootCmd keeps the documented
	// user-facing command tree checked by cmd_test.go while the binary and
	// executeWith expose `docdag hook` (including in --help).
	root.AddCommand(newHookCmd())
	root.SetIn(in)
	root.SetOut(out)
	root.SetErr(errW)
	root.SetArgs(args)
	err := root.Execute()
	if err != nil && err.Error() != "" {
		fmt.Fprintf(errW, "Error: %v\n", err)
	}
	return exitCode(err)
}

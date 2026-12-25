package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/lint"
	"github.com/Kaikei-e/DocDag/internal/newdoc"
	"github.com/Kaikei-e/DocDag/internal/parse"
	"github.com/Kaikei-e/DocDag/internal/render"
	"github.com/Kaikei-e/DocDag/model"
)

const (
	flagSupersedes = "supersedes"
	flagDependsOn  = "depends-on"
	flagEdgeAttr   = "edge-attr"
	flagRetract    = "retract"
	flagDryRun     = "dry-run"
	flagID         = "id"
	flagKind       = "kind"
	flagFixture    = "fixture"
)

func newNewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "new <title>",
		Short: "Create the next document from the corpus configuration",
		Long: "Create a new managed document with the next available identifier (or --id),\n" +
			"populate its frontmatter template and any requested edges or retractions.\n\n" +
			"Superseded predecessors are rewritten to status: superseded only when the new\n" +
			"document opens in a binding status (e.g. accepted). When it opens non-binding\n" +
			"(e.g. proposed), predecessors are left untouched until the successor is\n" +
			"promoted and validate reports status_drift.\n\n" +
			"Use --edge <type>=<ref> for any declared edge type (--supersedes and\n" +
			"--depends-on are shorthands), --edge-attr for edge attributes, and --retract\n" +
			"for retracts: entries. On a multi-kind corpus pass --kind, and pass --id\n" +
			"whenever the corpus or kind declares a custom id pattern. Pass --fixture <rule>\n" +
			"instead of a title to scaffold lint test fixtures for a configured rule.\n\n" +
			"The document is read back before it is written: a template: that drops a\n" +
			"requested edge, retraction or identifier exits 3 and writes nothing, and one that\n" +
			"drops only the title or the date is a warning on stderr.",
		Example: "  docdag new \"Use connection pooling\"\n" +
			"  docdag new \"Move thumbnails to object storage\" --supersedes 0002 --depends-on 0001\n" +
			"  docdag new \"Replace clause\" --kind clause --id UZ-V-007 --edge supersedes=UZ-V-001 --edge-attr supersedes.reason=conflict\n" +
			"  docdag new \"Correct link\" --retract 0002,depends-on,0001\n" +
			"  docdag new --fixture orphan_must",
		// A title is what a document is created from, and --fixture creates a
		// rule's fixture instead, whose documents are named after the rule.
		Args: cobra.MaximumNArgs(1),
		RunE: runNew,
	}
	cmd.Flags().StringArray(flagSupersedes, nil, "shorthand for --edge supersedes=<ref> (repeatable)")
	cmd.Flags().StringArray(flagDependsOn, nil, "shorthand for --edge depends-on=<ref> (repeatable)")
	cmd.Flags().StringArray(flagEdge, nil, "declared edge to add as <type>=<ref> (repeatable)")
	cmd.Flags().StringArray(flagEdgeAttr, nil, "edge attribute as <type>.<key>=<value> or <type>@<ref>.<key>=<value> (repeatable)")
	cmd.Flags().StringArray(flagRetract, nil, "retracts: entry as <from>,<edge>,<to> (repeatable)")
	cmd.Flags().Bool(flagDryRun, false, "print what would be written and write nothing")
	cmd.Flags().String(flagID, "", "identifier to create the document under, instead of the next free one")
	cmd.Flags().String(flagKind, "", "kind of document to create, on a corpus that declares kinds")
	cmd.Flags().String(flagFixture, "", "create the ruleid/ and ok/ fixture of a rule instead of a document")
	cmd.Flags().String(flagFixtures, lint.DefaultFixtureDir, "directory --fixture writes the fixture into")
	return cmd
}

// checkKind holds --kind and --id to the corpus they were given for. Which
// kind to create, under which identity rules and from which template, is a
// question a multi-kind corpus has no default answer to, and guessing one would
// write a document into the wrong directory; a corpus that declares no kinds
// has no name to answer with at all.
func checkKind(cfg config.Config, kind, id string) error {
	switch {
	case cfg.Multikind() && kind == "":
		return domainErr("new requires --kind on a multi-kind corpus, which declares %s",
			strings.Join(cfg.KindNames(), ", "))
	case !cfg.Multikind() && kind != "":
		return domainErr("--kind %q describes nothing on a corpus that declares no kinds", kind)
	case kind == "":
		if cfg.ID != "" && id == "" {
			return usageErr("corpus reads identifiers as %s, which cannot be auto-numbered: pass --%s", cfg.ID, flagID)
		}
		return nil
	}
	spec, declared := cfg.Kind(kind)
	if !declared {
		return domainErr("unknown kind %q, the configuration declares %s", kind, strings.Join(cfg.KindNames(), ", "))
	}
	// A declared identifier pattern is a spelling rather than a sequence, so
	// there is no next one to take: the caller has to say which.
	if spec.ID != "" && id == "" {
		return domainErr("kind %q reads identifiers as %s, which nothing counts up: pass --%s", kind, spec.ID, flagID)
	}
	return nil
}

func runNew(cmd *cobra.Command, args []string) error {
	format, err := outputFormat(cmd, formatText, formatJSON)
	if err != nil {
		return err
	}
	flags := cmd.Flags()
	fixture, err := flags.GetString(flagFixture)
	if err != nil {
		return usageErr("%v", err)
	}
	if fixture != "" {
		return runNewFixture(cmd, fixture, format)
	}
	if len(args) != 1 {
		return usageErr("new takes a title, or --%s <rule>", flagFixture)
	}
	supersedes, err := flags.GetStringArray(flagSupersedes)
	if err != nil {
		return usageErr("%v", err)
	}
	dependsOn, err := flags.GetStringArray(flagDependsOn)
	if err != nil {
		return usageErr("%v", err)
	}
	edgesRaw, err := flags.GetStringArray(flagEdge)
	if err != nil {
		return usageErr("%v", err)
	}
	edgeAttrsRaw, err := flags.GetStringArray(flagEdgeAttr)
	if err != nil {
		return usageErr("%v", err)
	}
	retractsRaw, err := flags.GetStringArray(flagRetract)
	if err != nil {
		return usageErr("%v", err)
	}
	dryRun, err := flags.GetBool(flagDryRun)
	if err != nil {
		return usageErr("%v", err)
	}
	id, err := flags.GetString(flagID)
	if err != nil {
		return usageErr("%v", err)
	}
	kind, err := flags.GetString(flagKind)
	if err != nil {
		return usageErr("%v", err)
	}

	edges := make([]newdoc.EdgeRef, 0, len(edgesRaw))
	for _, raw := range edgesRaw {
		parsed, err := newdoc.ParseEdgeFlag(raw)
		if err != nil {
			return creationErr(err)
		}
		edges = append(edges, parsed)
	}
	edgeAttrs := make([]newdoc.EdgeAttr, 0, len(edgeAttrsRaw))
	for _, raw := range edgeAttrsRaw {
		parsed, err := newdoc.ParseEdgeAttrFlag(raw)
		if err != nil {
			return creationErr(err)
		}
		edgeAttrs = append(edgeAttrs, parsed)
	}
	retracts := make([]newdoc.Retraction, 0, len(retractsRaw))
	for _, raw := range retractsRaw {
		parsed, err := newdoc.ParseRetractFlag(raw)
		if err != nil {
			return creationErr(err)
		}
		retracts = append(retracts, parsed)
	}

	g, cfg, err := loadGraph(cmd)
	if err != nil {
		return err
	}
	if err := checkKind(cfg, kind, id); err != nil {
		return err
	}
	root, err := os.Getwd()
	if err != nil {
		return ioErr(fmt.Errorf("working directory: %w", err))
	}
	req := newdoc.Request{
		ID:         id,
		Kind:       kind,
		Title:      args[0],
		Supersedes: supersedes,
		DependsOn:  dependsOn,
		Edges:      edges,
		EdgeAttrs:  edgeAttrs,
		Retracts:   retracts,
	}
	plan, err := newdoc.NewPlan(g, cfg, req)
	if err != nil {
		return creationErr(err)
	}
	for _, warning := range plan.Warnings {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", warning)
	}
	out := cmd.OutOrStdout()

	if dryRun {
		if err := render.CreationPlan(out, planReport(plan, root), cfg.EffectiveStatus(), format == formatJSON); err != nil {
			return ioErr(err)
		}
		return nil
	}
	path, err := plan.Apply()
	if err != nil {
		return creationErr(err)
	}
	if err := render.CreatedPath(out, parse.LocalPath(root, path), format == formatJSON); err != nil {
		return ioErr(err)
	}
	return nil
}

// creationErr maps creation errors onto CLI exit codes: invalid caller input
// (exit 2), domain errors (exit 1), and I/O or configuration errors (exit 3).
func creationErr(err error) error {
	switch {
	case errors.Is(err, newdoc.ErrInvalidInput):
		return usageErr("%v", err)
	case errors.Is(err, model.ErrUnknownID), errors.Is(err, model.ErrIDConflict):
		return domainErr("%v", err)
	default:
		return ioErr(fmt.Errorf("create document: %w", err))
	}
}

// planReport names every file a plan touches the way a caller standing in root
// would type it, so a plan reads like the findings a validation prints.
func planReport(plan newdoc.Plan, root string) render.Plan {
	out := render.Plan{
		ID:       plan.ID,
		Path:     parse.LocalPath(root, plan.Path),
		Exists:   plan.Exists,
		Rewrites: make([]render.PlanRewrite, 0, len(plan.Rewrites)),
	}
	for _, r := range plan.Rewrites {
		out.Rewrites = append(out.Rewrites, render.PlanRewrite{Path: parse.LocalPath(root, r.Path), Status: r.Status})
	}
	return out
}

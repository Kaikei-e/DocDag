package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/graph"
	"github.com/Kaikei-e/DocDag/internal/render"
)

func newResolveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "resolve <ref>",
		Short: "Print the documents that currently supersede a reference",
		Long: "Follow supersedes edges forward from <ref> to the currently binding leaf\n" +
			"documents that stand in for it.\n\n" +
			"<ref> accepts a document ID, filename, or managed file path. Non-binding\n" +
			"successors along the chain are reported as pending rather than resolved.",
		Example: "  docdag resolve 0002\n" +
			"  docdag resolve 0002 --fields id,status,title\n" +
			"  docdag resolve docs/adr/0002-store-thumbnails-on-disk.md --format json\n" +
			"  docdag resolve 0002 --as-of 2027-01-01",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(cmd, formatText, formatJSON)
			if err != nil {
				return err
			}
			envelope, err := envelopeFlag(cmd, format)
			if err != nil {
				return err
			}
			asOf, err := asOfToday(cmd)
			if err != nil {
				return err
			}
			c, err := loadCorpus(cmd)
			if err != nil {
				return err
			}
			defer c.close()
			g, cfg := c.graph, c.cfg
			fields, err := recordFields(cmd, cfg)
			if err != nil {
				return err
			}
			if err := requireSupersedes(cfg); err != nil {
				return err
			}
			id, err := normalize(g, cfg, args[0])
			if err != nil {
				return err
			}
			ids, pending, err := graph.ResolveWithPending(g, cfg, id, config.EdgeSupersedes, asOf)
			if err != nil {
				return domainErr("%v", err)
			}
			out := cmd.OutOrStdout()
			base := render.Records(g, ids)
			if format == formatJSON {
				records := render.WithPending(withAllColumns(g, cfg, base, asOf), pending)
				header := render.Header{PresetVersion: cfg.PresetVersion, AsOf: graph.AsOfDay(asOf), At: c.at}
				err = writeRecordsJSON(out, records, envelope, header)
			} else {
				records := withColumns(g, cfg, base, fields, asOf)
				err = render.RecordsText(out, records, fields)
				if err != nil {
					return ioErr(err)
				}
				for _, p := range pending {
					fmt.Fprintf(cmd.ErrOrStderr(), "note: %s supersedes %s but is %s; not yet binding\n", p.ID, p.Predecessor, p.Status)
				}
			}
			if err != nil {
				return ioErr(err)
			}
			return nil
		},
	}
	addAsOfFlag(cmd, "today")
	addAtFlag(cmd)
	addFieldsFlag(cmd)
	addEnvelopeFlag(cmd)
	return cmd
}

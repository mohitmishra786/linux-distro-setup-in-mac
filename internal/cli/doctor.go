package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/mohitmishra786/distrolab/internal/report"
	"github.com/mohitmishra786/distrolab/internal/runner"
)

// doctorImage is the distribution that doctor tries, chosen for its small size.
const doctorImage = "alpine"

func newDoctor() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check the container engine, memory, disk and emulation",
		Long: `Try what every run needs: an engine that answers, an image download, a container
that can mount the current directory, and working limits. A warning means that
DistroLab works with a limit. A failure gives the exit status 1.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := checkFormat(format, "text", "json"); err != nil {
				return err
			}
			dists, err := selectDistributions([]string{doctorImage})
			if err != nil {
				return internalError{err}
			}
			dir, err := os.Getwd()
			if err != nil {
				return internalError{err}
			}
			eng, err := detect(cmd)
			if err != nil {
				return err
			}
			findings := runner.Doctor(cmd.Context(), eng, dists[0], dir, runner.Options{
				Memory: 2 << 30, PIDs: 512, Timeout: time.Minute, Log: logger(cmd.ErrOrStderr()),
			})
			if err := cmd.Context().Err(); err != nil {
				return err
			}
			if err := printFindings(cmd.OutOrStdout(), format, findings); err != nil {
				return internalError{err}
			}
			if slices.ContainsFunc(findings, func(f runner.Finding) bool { return f.Status == runner.CheckFailed }) {
				return errFailed
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "text", "text or json")
	return cmd
}

func printFindings(w io.Writer, format string, findings []runner.Finding) error {
	if format == "json" {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"schema": report.Schema, "checks": findings})
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, f := range findings {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", f.Status, f.Name, f.Detail)
		if f.Fix != "" {
			fmt.Fprintf(tw, "\t\t%s\n", f.Fix)
		}
	}
	return tw.Flush()
}

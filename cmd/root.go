// Package cmd wires the MailCatcher CLI (cobra), mirroring rr_backend's command structure.
package cmd

import "github.com/spf13/cobra"

// Execute runs the root command.
func Execute() error {
	root := &cobra.Command{
		Use:   "mailcatcher",
		Short: "In-memory SMTP catch-all with a Mailpit-compatible HTTP API",
		Long: "MailCatcher captures SMTP mail into an in-memory store and exposes a Mailpit-compatible\n" +
			"HTTP API (search / message / delete). It is concurrency-correct under heavy parallel\n" +
			"access, unlike Mailpit's SQLite store. Intended for E2E test suites.",
	}
	root.AddCommand(newServeCommand())
	return root.Execute()
}

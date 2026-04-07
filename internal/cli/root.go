package cli

import (
	"os"

	"github.com/spf13/cobra"
)

// Execute runs the offload CLI.
func Execute() error {
	root := &cobra.Command{
		Use:   "offload",
		Short: "OffloadML distributed execution CLI",
		Long:  "OffloadML bootstraps k3s clusters and schedules tasks as Kubernetes workloads.",
	}
	root.SetOut(os.Stdout)
	root.SetErr(os.Stderr)

	root.AddCommand(newUpCommand())
	root.AddCommand(newJoinCommand())
	root.AddCommand(newRunCommand())
	root.AddCommand(newSubmitCommand())
	root.AddCommand(newStatusCommand())
	root.AddCommand(newLogsCommand())
	root.AddCommand(newFetchCommand())
	root.AddCommand(newClusterCommand())
	root.AddCommand(newAdminCommand())
	root.AddCommand(newUserCommand())
	root.AddCommand(newDoctorCommand())

	return root.Execute()
}

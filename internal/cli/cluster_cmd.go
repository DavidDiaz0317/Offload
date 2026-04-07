package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newClusterCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cluster",
		Short: "Manage local cluster selections",
	}
	cmd.AddCommand(newClusterCurrentCommand())
	cmd.AddCommand(newClusterListCommand())
	cmd.AddCommand(newClusterUseCommand())
	return cmd
}

func newClusterCurrentCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "current",
		Short: "Show the current cluster",
		RunE: func(cmd *cobra.Command, args []string) error {
			name, err := resolveClusterName("")
			if err != nil {
				return err
			}
			cmd.Println(name)
			return nil
		},
	}
}

func newClusterListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List configured clusters",
		RunE: func(cmd *cobra.Command, args []string) error {
			names, err := listConfiguredClusters()
			if err != nil {
				return err
			}
			if len(names) == 0 {
				return fmt.Errorf("no configured clusters found")
			}

			current, err := readCurrentCluster()
			if err != nil {
				current = ""
			}

			for _, name := range names {
				cfg, loadErr := loadClusterConfig(name)
				prefix := " "
				if name == current {
					prefix = "*"
				}
				if loadErr != nil {
					cmd.Printf("%s %s\n", prefix, name)
					continue
				}
				cmd.Printf("%s %s\tserver=%s\tnamespace=%s\n", prefix, name, cfg.Server, cfg.Namespace)
			}
			return nil
		},
	}
}

func newClusterUseCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "use <name>",
		Short: "Set the current cluster",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if _, err := loadClusterConfig(name); err != nil {
				return err
			}
			if err := setCurrentCluster(name); err != nil {
				return err
			}
			cmd.Printf("current_cluster=%s\n", name)
			return nil
		},
	}
}

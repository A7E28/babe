package main

import (
	"github.com/spf13/cobra"

	"github.com/A7E28/babe/internal/device"
	"github.com/A7E28/babe/internal/platform"
)

func newToolsCmd(client *device.Client, pm platform.PlatformManager) *cobra.Command {
	toolsCmd := &cobra.Command{
		Use:     "tools",
		Short:   "Manage Android SDK platform-tools (adb and fastboot)",
		Long:    "Manage Android SDK platform-tools (adb and fastboot).",
		GroupID: "core",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if isJSON(cmd) {
				return handleToolsStatusJSON(cmd, client, pm)
			}
			if err := checkPlatformTools(client, pm); err != nil {
				return err
			}
			return runBabeSetup(cmd.OutOrStdout(), pm, false, true)
		},
	}

	statusCmd := &cobra.Command{
		Use:     "status",
		Aliases: []string{"check"},
		Short:   "Check installation status and PATH availability",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if isJSON(cmd) {
				return handleToolsStatusJSON(cmd, client, pm)
			}
			if err := checkPlatformTools(client, pm); err != nil {
				return err
			}
			return runBabeSetup(cmd.OutOrStdout(), pm, false, true)
		},
	}

	var updateForce, updateCheck bool
	updateCmd := &cobra.Command{
		Use:     "update",
		Aliases: []string{"install", "download"},
		Short:   "Download or update platform-tools to latest Google release",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if isJSON(cmd) {
				return handleUpdateToolsJSON(cmd, client, updateForce, updateCheck)
			}
			return downloadOrUpdatePlatformTools(cmd.OutOrStdout(), client, pm, updateForce, updateCheck)
		},
	}
	updateCmd.Flags().BoolVarP(&updateForce, "force", "f", false, "Force download/reinstall even if already up to date")
	updateCmd.Flags().BoolVarP(&updateCheck, "check", "c", false, "Check for updates without downloading")
	updateCmd.MarkFlagsMutuallyExclusive("force", "check")

	var setupForce, setupStatus bool
	setupCmd := &cobra.Command{
		Use:   "setup",
		Short: "Configure babe binary and platform-tools in user PATH",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if isJSON(cmd) {
				return handleSetupJSON(cmd, pm, setupForce, setupStatus)
			}
			return runBabeSetup(cmd.OutOrStdout(), pm, setupForce, setupStatus)
		},
	}
	setupCmd.Flags().BoolVarP(&setupForce, "force", "f", false, "Force overwrite canonical binary")
	setupCmd.Flags().BoolVarP(&setupStatus, "status", "s", false, "Check setup status without modifying system")
	setupCmd.MarkFlagsMutuallyExclusive("force", "status")

	toolsCmd.AddCommand(statusCmd, updateCmd, setupCmd)
	return toolsCmd
}

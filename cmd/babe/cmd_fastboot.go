package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/A7E28/babe/internal/fastboot"
	"github.com/A7E28/babe/internal/ui"
)

func newFastbootCmd(fbClient *fastboot.Client) *cobra.Command {
	var forceFlash bool
	var dryRunFlash bool

	cmd := &cobra.Command{
		Use:     "fastboot",
		Aliases: []string{"fb"},
		Short:   "Manage devices in Fastboot / Bootloader mode",
		Long:    "Manage devices in Fastboot / Bootloader mode.",
		GroupID: "device",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if isJSON(cmd) {
				return fmt.Errorf("subcommand required")
			}
			return cmd.Help()
		},
	}

	devsCmd := &cobra.Command{
		Use:     "devices",
		Aliases: []string{"list", "ls"},
		Short:   "List attached fastboot devices",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			devs, err := fbClient.GetConnectedDevices(context.Background())
			if err != nil {
				return err
			}
			if isJSON(cmd) {
				if devs == nil {
					devs = []fastboot.Device{}
				}
				return writeJSON(cmd.OutOrStdout(), fastbootListReport{Count: len(devs), Devices: devs})
			}
			if len(devs) == 0 {
				ui.Warn("No devices attached in Fastboot mode.")
				return nil
			}
			ui.RenderFastbootDevices(devs)
			return nil
		},
	}

	var infoSerial string
	infoCmd := &cobra.Command{
		Use:     "info",
		Aliases: []string{"getvar"},
		Short:   "Inspect bootloader lock state, current slot & variables",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			target, err := resolveFastbootDevice(cmd, fbClient, infoSerial)
			if err != nil {
				return err
			}
			info, err := fbClient.GetDeviceInfo(context.Background(), target)
			if err != nil {
				return err
			}
			if isJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), info)
			}
			ui.RenderFastbootInfo(info)
			return nil
		},
	}
	infoCmd.Flags().StringVarP(&infoSerial, "serial", "s", "", "Target specific fastboot device serial")

	var slotSerial string
	slotCmd := &cobra.Command{
		Use:   "slot <a|b>",
		Short: "Switch active A/B boot slot",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target, err := resolveFastbootDevice(cmd, fbClient, slotSerial)
			if err != nil {
				return err
			}
			slot := strings.ToLower(strings.TrimSpace(args[0]))
			if err := fbClient.SetActiveSlot(context.Background(), target, slot); err != nil {
				return err
			}
			if isJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), slotReport{Serial: target, ActiveSlot: slot})
			}
			ui.Success("Active slot set to %s on %s.", strings.ToUpper(slot), target)
			return nil
		},
	}
	slotCmd.Flags().StringVarP(&slotSerial, "serial", "s", "", "Target specific fastboot device serial")

	var flashSerial string
	flashCmd := &cobra.Command{
		Use:   "flash <partition> <image-file>",
		Short: "Flash partition image with pre-flight safety checks & SHA-256 verification",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			target, err := resolveFastbootDevice(cmd, fbClient, flashSerial)
			if err != nil {
				return err
			}
			return runCLIFastbootFlash(
				context.Background(),
				cmd.OutOrStdout(),
				fbClient,
				target,
				args[0],
				args[1],
				forceFlash,
				dryRunFlash,
				isJSON(cmd),
			)
		},
	}
	flashCmd.Flags().StringVarP(&flashSerial, "serial", "s", "", "Target specific fastboot device serial")
	flashCmd.Flags().BoolVar(&forceFlash, "force", false, "Override pre-flash safety blockers")
	flashCmd.Flags().BoolVar(&dryRunFlash, "dry-run", false, "Run pre-flash safety checks without writing to the device")

	cmd.AddCommand(devsCmd, infoCmd, slotCmd, flashCmd)
	return cmd
}

func resolveFastbootDevice(cmd *cobra.Command, fbClient *fastboot.Client, explicitSerial string) (string, error) {
	devs, err := fbClient.GetConnectedDevices(context.Background())
	if err != nil {
		return "", fmt.Errorf("list fastboot devices: %w", err)
	}
	if explicitSerial != "" {
		for _, d := range devs {
			if d.Serial == explicitSerial {
				return d.Serial, nil
			}
		}
		return "", fmt.Errorf("fastboot device %q: %w", explicitSerial, fastboot.ErrFastbootNotFound)
	}
	if len(devs) == 0 {
		return "", fastboot.ErrNoFastbootDevices
	}
	if len(devs) == 1 {
		return devs[0].Serial, nil
	}
	if !isJSON(cmd) {
		ui.RenderFastbootDevices(devs)
	}
	return "", fmt.Errorf("multiple fastboot devices detected; specify target with -s <serial>")
}

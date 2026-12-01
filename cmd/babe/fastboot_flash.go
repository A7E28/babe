package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/A7E28/babe/internal/fastboot"
	"github.com/A7E28/babe/internal/platform"
	"github.com/A7E28/babe/internal/ui"
)

func runCLIFastbootFlash(
	ctx context.Context,
	out io.Writer,
	fbClient *fastboot.Client,
	serial, partition, imgPath string,
	force, dryRun, jsonMode bool,
) error {
	report, err := fbClient.PreflightFlashCheck(ctx, serial, partition, imgPath)
	if err != nil {
		return err
	}

	if dryRun {
		if jsonMode {
			return writeJSON(out, flashReport{
				Serial:    serial,
				Partition: partition,
				Image:     imgPath,
				Flashed:   false,
				DryRun:    true,
				Preflight: report,
			})
		}
		ui.RenderPreflightReportTo(out, report)
		fmt.Fprintln(out)
		ui.InfoTo(out, "Dry run complete; no data was written to the device.")
		return nil
	}

	if !report.Passed && !force {
		if !jsonMode {
			ui.RenderPreflightReportTo(out, report)
		}
		return fmt.Errorf("pre-flash safety check blocked flashing %s: %s (pass --force to override)",
			report.ResolvedPartition, strings.Join(report.Blockers, "; "))
	}

	if !report.Passed && force {
		report.Forced = true
	}

	if !jsonMode {
		ui.RenderPreflightReportTo(out, report)
		fmt.Fprintf(out, "\nVerifying SHA256 and flashing %s -> %s on %s...\n", imgPath, partition, serial)
	}

	digest, err := fbClient.FlashPartition(ctx, serial, partition, imgPath)
	if !jsonMode && digest != "" {
		ui.InfoTo(out, "Image SHA256: %s", digest)
	}
	if err != nil {
		return err
	}

	if jsonMode {
		return writeJSON(out, flashReport{
			Serial:    serial,
			Partition: partition,
			Image:     imgPath,
			SHA256:    digest,
			Flashed:   true,
			Forced:    report.Forced,
			Preflight: report,
		})
	}
	ui.SuccessTo(out, "Partition %q flashed successfully.", partition)
	return nil
}

func runInteractiveFastbootFlash(fbClient *fastboot.Client, pm platform.PlatformManager, reader *bufio.Reader) {
	serial, err := selectFastbootDevice(fbClient, reader)
	if err != nil {
		ui.Warn("%v", err)
		return
	}
	ui.Prompt(fmt.Sprintf("%s ", ui.White("Target partition name (e.g. boot, init_boot, vendor_boot, recovery):")))
	partition, ok := readLine(reader)
	if !ok {
		return
	}
	if partition == "" {
		ui.Warn("Partition name is required.")
		return
	}
	imgPath := promptFileWithFallback(pm, reader, "Select Partition Image (.img)")
	if imgPath == "" {
		return
	}

	report, err := fbClient.PreflightFlashCheck(context.Background(), serial, partition, imgPath)
	if err != nil {
		ui.Error("Pre-flash check failed: %v", err)
		return
	}
	ui.RenderPreflightReport(report)

	if !report.Passed {
		ui.Prompt(fmt.Sprintf("\n%s ", ui.Red("Safety blockers detected. Type FORCE to override and flash anyway (or press Enter to cancel):")))
		confirm, ok := readLine(reader)
		if !ok || confirm != "FORCE" {
			ui.Warn("Flash aborted.")
			return
		}
		report.Forced = true
	} else {
		ui.Prompt(fmt.Sprintf("\n%s ", ui.White(fmt.Sprintf("Proceed flashing %s -> %s on %s? [y/N]:", imgPath, report.ResolvedPartition, serial))))
		confirm, ok := readLine(reader)
		if !ok || (strings.ToLower(confirm) != "y" && strings.ToLower(confirm) != "yes") {
			ui.Warn("Flash cancelled.")
			return
		}
	}

	fmt.Printf("Verifying SHA256 and flashing %s -> %s...\n", imgPath, report.ResolvedPartition)
	digest, err := fbClient.FlashPartition(context.Background(), serial, partition, imgPath)
	if digest != "" {
		ui.Info("Image SHA256: %s", digest)
	}
	if err != nil {
		ui.Error("%v", err)
		return
	}
	ui.Success("Partition %q flashed successfully.", report.ResolvedPartition)
}

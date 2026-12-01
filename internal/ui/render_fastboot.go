package ui

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/A7E28/babe/internal/fastboot"
)

func RenderPreflightReport(report *fastboot.PreflightReport) {
	RenderPreflightReportTo(os.Stdout, report)
}

func RenderPreflightReportTo(w io.Writer, report *fastboot.PreflightReport) {
	if report == nil {
		return
	}
	if w == nil {
		w = os.Stdout
	}

	fmt.Fprintf(w, "\n%s %s\n", Gray("───"), White("Pre-Flash Safety Check"))

	targetDesc := BoldCyan(sanitizeTerminalText(report.Serial))
	if report.Product != "" {
		targetDesc += " " + Gray("("+sanitizeTerminalText(report.Product)+")")
	}
	fmt.Fprintf(w, "  %s %s\n", Gray("Target Device:  "), targetDesc)

	if report.Mode != "" {
		fmt.Fprintf(w, "  %s %s\n", Gray("Fastboot Mode:  "), Cyan(sanitizeTerminalText(report.Mode)))
	}

	lockLabel := Gray("Unknown")
	switch report.LockState {
	case "unlocked":
		lockLabel = Yellow("Unlocked")
	case "locked":
		lockLabel = Red("Locked")
	}
	fmt.Fprintf(w, "  %s %s\n", Gray("Bootloader:     "), lockLabel)

	partDesc := BoldCyan(sanitizeTerminalText(report.ResolvedPartition))
	if report.TargetSlot != "" {
		partDesc += " " + Gray("(slot "+strings.ToUpper(sanitizeTerminalText(report.TargetSlot))+")")
	}
	if report.PartitionSize > 0 {
		partDesc += " " + Gray(fmt.Sprintf("[%.2f MiB]", float64(report.PartitionSize)/(1024*1024)))
	}
	fmt.Fprintf(w, "  %s %s\n", Gray("Target Part:    "), partDesc)

	if img := report.Image; img != nil {
		sizeLabel := fmt.Sprintf("%.2f MiB", float64(img.FileSize)/(1024*1024))
		if img.FileSize < 1024*1024 {
			sizeLabel = fmt.Sprintf("%d bytes", img.FileSize)
		}
		fmt.Fprintf(w, "  %s %s %s\n", Gray("Image File:     "), White(sanitizeTerminalText(img.FilePath)), Gray("("+sizeLabel+", "+sanitizeTerminalText(img.Format)+")"))
		if img.IsSparse && img.UnsparsedSize > 0 {
			fmt.Fprintf(w, "  %s %s\n", Gray("Unsparsed Size: "), Cyan(fmt.Sprintf("%.2f MiB (%d bytes)", float64(img.UnsparsedSize)/(1024*1024), img.UnsparsedSize)))
		}
		if img.BootInfo != nil {
			fmt.Fprintf(w, "  %s %s\n", Gray("Boot Header:    "), Cyan(fmt.Sprintf("v%d (kernel %d B, ramdisk %d B)",
				img.BootInfo.HeaderVersion, img.BootInfo.KernelSize, img.BootInfo.RamdiskSize)))
		} else if img.Format == "vendor_boot" || img.InnerFormat == "vendor_boot" {
			fmt.Fprintf(w, "  %s %s\n", Gray("Vendor Boot:    "), Cyan(fmt.Sprintf("VNDRBOOT v%d", img.VendorBootVer)))
		}
	}

	for _, b := range report.Blockers {
		fmt.Fprintf(w, "  %s %s\n", wrap(ansiBoldRed, "[ERROR]"), White(sanitizeTerminalText(b)))
	}
	for _, warnMsg := range report.Warnings {
		fmt.Fprintf(w, "  %s %s\n", wrap(ansiBoldWarn, "[!]"), sanitizeTerminalText(warnMsg))
	}

	switch {
	case !report.Passed && report.Forced:
		fmt.Fprintf(w, "  %s %s\n", wrap(ansiBoldWarn, "[!]"), Yellow("Blockers overridden with --force"))
	case !report.Passed:
		fmt.Fprintf(w, "  %s %s\n", wrap(ansiBoldRed, "[ERROR]"), Red("Preflight blocked flashing"))
	case len(report.Warnings) > 0:
		fmt.Fprintf(w, "  %s %s\n", wrap(ansiBoldWarn, "[!]"), Yellow("Preflight passed with warnings"))
	default:
		fmt.Fprintf(w, "  %s %s\n", wrap(ansiBoldGreen, "[OK]"), Green("Preflight checks passed"))
	}
}

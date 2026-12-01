package ui

import (
	"bytes"
	"strings"
	"testing"

	"github.com/A7E28/babe/internal/fastboot"
	"github.com/A7E28/babe/internal/image"
)

func TestRenderFastbootInfo_LockStatesAndSanitization(t *testing.T) {
	t.Setenv("NO_COLOR", "1")

	outUnknown := captureOutput(func() {
		RenderFastbootInfo(&fastboot.DeviceInfo{Serial: "MTK\x1b[31m1", Product: "mt6789"})
	})
	if !strings.Contains(outUnknown, "Unknown") || strings.Contains(outUnknown, "No (Locked)") {
		t.Errorf("expected Unknown lock state when empty, got:\n%s", outUnknown)
	}
	if strings.Contains(outUnknown, "\x1b") {
		t.Errorf("expected ANSI escapes stripped, got %q", outUnknown)
	}

	outMoto := captureOutput(func() {
		RenderFastbootInfo(&fastboot.DeviceInfo{
			Serial:      "MOTO1",
			SecureState: "oem_locked",
			IsUserspace: "yes",
		})
	})
	if !strings.Contains(outMoto, "No (Locked)") || !strings.Contains(outMoto, "fastbootd") {
		t.Errorf("expected locked + fastbootd output, got:\n%s", outMoto)
	}
}

func TestRenderPreflightReportTo(t *testing.T) {
	t.Setenv("NO_COLOR", "1")

	var buf bytes.Buffer
	RenderPreflightReportTo(&buf, &fastboot.PreflightReport{
		Serial:            "SER1\x1b[2J",
		Product:           "husky",
		Mode:              "bootloader",
		LockState:         "locked",
		RequestedPart:     "boot",
		BasePartition:     "boot",
		TargetSlot:        "b",
		ResolvedPartition: "boot_b",
		PartitionSize:     64 * 1024 * 1024,
		Image: &fastboot.ImageInspection{
			FilePath: "boot.img",
			FileSize: 1024 * 1024,
			Format:   "android_boot",
			BootInfo: &image.BootImageInfo{HeaderVersion: 4, KernelSize: 1234, RamdiskSize: 0},
		},
		Blockers: []string{"bootloader is locked"},
		Warnings: []string{"partition check warning"},
		Status:   fastboot.PreflightBlock,
		Passed:   false,
	})

	out := buf.String()
	if strings.Contains(out, "\x1b") {
		t.Errorf("expected ANSI escapes stripped, got %q", out)
	}
	for _, want := range []string{"boot_b", "slot B", "64.00 MiB", "v4", "[ERROR] bootloader is locked", "[!] partition check warning", "Preflight blocked flashing"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in preflight render:\n%s", want, out)
		}
	}

	buf.Reset()
	RenderPreflightReportTo(&buf, &fastboot.PreflightReport{
		Serial:            "SER1",
		LockState:         "unlocked",
		ResolvedPartition: "boot_a",
		TargetSlot:        "a",
		Blockers:          []string{},
		Warnings:          []string{},
		Status:            fastboot.PreflightPass,
		Passed:            true,
	})
	if !strings.Contains(buf.String(), "[OK] Preflight checks passed") {
		t.Errorf("expected [OK] Preflight checks passed, got:\n%s", buf.String())
	}
}

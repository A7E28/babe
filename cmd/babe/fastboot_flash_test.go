package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/A7E28/babe/internal/device"
	"github.com/A7E28/babe/internal/fastboot"
	"github.com/A7E28/babe/internal/platform"
)

func setupFastbootStub(t *testing.T, getvarBody string) (*fastboot.Client, string, string) {
	t.Helper()
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "devices.txt"), []byte("SER123\tfastboot\n"), 0644); err != nil {
		t.Fatalf("write devices.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "getvar.txt"), []byte(getvarBody), 0644); err != nil {
		t.Fatalf("write getvar.txt: %v", err)
	}

	markerPath := filepath.Join(dir, "flashed.marker")
	var binPath string
	if runtime.GOOS == "windows" {
		binPath = filepath.Join(dir, "fastboot.cmd")
		script := "@echo off\r\n" +
			"if \"%~1\"==\"devices\" (\r\n  type \"%~dp0devices.txt\"\r\n  exit /b 0\r\n)\r\n" +
			"if \"%~3\"==\"getvar\" (\r\n  type \"%~dp0getvar.txt\" >&2\r\n  exit /b 0\r\n)\r\n" +
			"if \"%~3\"==\"flash\" (\r\n  echo %~4 %~5>\"%~dp0flashed.marker\"\r\n  exit /b 0\r\n)\r\n" +
			"exit /b 1\r\n"
		if err := os.WriteFile(binPath, []byte(script), 0755); err != nil {
			t.Fatalf("write fastboot.cmd: %v", err)
		}
	} else {
		binPath = filepath.Join(dir, "fastboot")
		script := "#!/bin/sh\n" +
			"DIR=$(dirname \"$0\")\n" +
			"if [ \"$1\" = \"devices\" ]; then cat \"$DIR/devices.txt\"; exit 0; fi\n" +
			"if [ \"$3\" = \"getvar\" ]; then cat \"$DIR/getvar.txt\" >&2; exit 0; fi\n" +
			"if [ \"$3\" = \"flash\" ]; then printf '%s %s\\n' \"$4\" \"$5\" > \"$DIR/flashed.marker\"; exit 0; fi\n" +
			"exit 1\n"
		if err := os.WriteFile(binPath, []byte(script), 0755); err != nil {
			t.Fatalf("write fastboot stub: %v", err)
		}
	}

	fb := fastboot.NewClient()
	fb.SetBinaryPath(binPath)
	return fb, dir, markerPath
}

func runFastbootCLI(fb *fastboot.Client, args ...string) (string, string, error) {
	cmd := newRootCmd(device.NewClient(), fb, platform.DefaultManager())
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	err := executeRootCmd(cmd, args)
	return stdout.String(), stderr.String(), err
}

func writeValidBootImage(t *testing.T, dir string) string {
	t.Helper()
	buf := make([]byte, 2048)
	copy(buf[0:8], []byte("ANDROID!"))
	binary.LittleEndian.PutUint32(buf[8:12], 123456)
	binary.LittleEndian.PutUint32(buf[40:44], 4)
	p := filepath.Join(dir, "boot.img")
	if err := os.WriteFile(p, buf, 0644); err != nil {
		t.Fatalf("write boot.img: %v", err)
	}
	return p
}

const gkiGetvarFixture = `(bootloader) product: husky
(bootloader) unlocked: yes
(bootloader) current-slot: b
(bootloader) is-userspace: no
(bootloader) has-slot:boot: yes
(bootloader) has-slot:init_boot: yes
(bootloader) partition-type:boot_b: raw
(bootloader) partition-size:boot_b: 0x04000000
all: Done!!
Finished. Total time: 0.015s
`

func TestFastbootFlash_BlockedAndDryRunAndForceJSON(t *testing.T) {
	fb, dir, markerPath := setupFastbootStub(t, gkiGetvarFixture)
	badZip := filepath.Join(dir, "bad.zip")
	if err := os.WriteFile(badZip, []byte("PK\x03\x04not-a-boot-img"), 0644); err != nil {
		t.Fatalf("write bad.zip: %v", err)
	}

	// 1. Blocked flash -> error JSON on stderr, empty stdout, fastboot flash NOT invoked.
	out, errOut, err := runFastbootCLI(fb, "fastboot", "flash", "boot", badZip, "--json")
	if err == nil {
		t.Fatalf("expected preflight block error")
	}
	if out != "" {
		t.Errorf("expected empty stdout on block, got %q", out)
	}
	var errGot errorReport
	if jErr := json.Unmarshal([]byte(errOut), &errGot); jErr != nil {
		t.Fatalf("expected stderr JSON error, got %q: %v", errOut, jErr)
	}
	if !strings.Contains(errGot.Error, "ZIP archive") {
		t.Errorf("expected ZIP archive reason in error, got %q", errGot.Error)
	}
	if _, statErr := os.Stat(markerPath); !os.IsNotExist(statErr) {
		t.Fatalf("fastboot flash must not be invoked when blocked")
	}

	// 2. Dry run on blocked image -> JSON flashReport on stdout, empty stderr, flash NOT invoked.
	out, errOut, err = runFastbootCLI(fb, "fastboot", "flash", "boot", badZip, "--dry-run", "--json")
	if err != nil {
		t.Fatalf("dry-run --json failed: %v (stderr: %s)", err, errOut)
	}
	if errOut != "" {
		t.Errorf("expected empty stderr on dry-run --json, got %q", errOut)
	}
	var dryRep flashReport
	if jErr := json.Unmarshal([]byte(out), &dryRep); jErr != nil {
		t.Fatalf("invalid dry-run JSON %q: %v", out, jErr)
	}
	if !dryRep.DryRun || dryRep.Flashed || dryRep.Preflight == nil || dryRep.Preflight.Passed {
		t.Errorf("unexpected dry-run report: %+v", dryRep)
	}
	if _, statErr := os.Stat(markerPath); !os.IsNotExist(statErr) {
		t.Fatalf("fastboot flash must not be invoked during dry-run")
	}

	// 3. Valid flash -> flashed: true, 64-char sha256, resolved_partition: boot_b, flash invoked.
	validBoot := writeValidBootImage(t, dir)
	out, errOut, err = runFastbootCLI(fb, "fastboot", "flash", "boot", validBoot, "--json")
	if err != nil {
		t.Fatalf("valid flash --json failed: %v (stderr: %s)", err, errOut)
	}
	var okRep flashReport
	if jErr := json.Unmarshal([]byte(out), &okRep); jErr != nil {
		t.Fatalf("invalid flash JSON %q: %v", out, jErr)
	}
	if !okRep.Flashed || len(okRep.SHA256) != 64 || okRep.Partition != "boot" ||
		okRep.Preflight == nil || !okRep.Preflight.Passed || okRep.Preflight.ResolvedPartition != "boot_b" {
		t.Errorf("unexpected valid flash report: %+v", okRep)
	}
	markerBytes, mErr := os.ReadFile(markerPath)
	if mErr != nil || !strings.HasPrefix(string(markerBytes), "boot ") {
		t.Errorf("expected fastboot flash marker with original 'boot' partition, got %q (%v)", string(markerBytes), mErr)
	}

	// 4. Forced flash on blocked file -> forced: true, flashed: true.
	_ = os.Remove(markerPath)
	out, errOut, err = runFastbootCLI(fb, "fastboot", "flash", "boot", badZip, "--force", "--json")
	if err != nil {
		t.Fatalf("forced flash --json failed: %v (stderr: %s)", err, errOut)
	}
	var forceRep flashReport
	if jErr := json.Unmarshal([]byte(out), &forceRep); jErr != nil {
		t.Fatalf("invalid force JSON %q: %v", out, jErr)
	}
	if !forceRep.Forced || !forceRep.Flashed || forceRep.Preflight == nil || !forceRep.Preflight.Forced {
		t.Errorf("unexpected force flash report: %+v", forceRep)
	}
	if _, statErr := os.Stat(markerPath); statErr != nil {
		t.Errorf("expected fastboot flash to be invoked under --force")
	}

	// 5. --force on valid boot image -> forced stays false in both report levels.
	out, errOut, err = runFastbootCLI(fb, "fastboot", "flash", "boot", validBoot, "--force", "--json")
	if err != nil {
		t.Fatalf("valid --force --json failed: %v (stderr: %s)", err, errOut)
	}
	var noNeedForce flashReport
	if jErr := json.Unmarshal([]byte(out), &noNeedForce); jErr != nil {
		t.Fatalf("invalid JSON %q: %v", out, jErr)
	}
	if noNeedForce.Forced || (noNeedForce.Preflight != nil && noNeedForce.Preflight.Forced) {
		t.Errorf("expected forced=false when no blockers were overridden, got %+v", noNeedForce)
	}

	// 6. Human --dry-run on blocked file -> exit 0, no duplicate stderr, no flash.
	_ = os.Remove(markerPath)
	out, errOut, err = runFastbootCLI(fb, "fastboot", "flash", "boot", badZip, "--dry-run")
	if err != nil {
		t.Fatalf("human dry-run should exit 0 like --json, got %v (stderr: %s)", err, errOut)
	}
	if errOut != "" || !strings.Contains(out, "Dry run complete") {
		t.Errorf("unexpected human dry-run output: out=%q err=%q", out, errOut)
	}
}

func TestFastbootInfo_AdditiveJSONFields(t *testing.T) {
	fb, _, _ := setupFastbootStub(t, gkiGetvarFixture)
	out, errOut, err := runFastbootCLI(fb, "fastboot", "info", "--json")
	if err != nil {
		t.Fatalf("fastboot info --json failed: %v (stderr: %s)", err, errOut)
	}
	var decoded map[string]any
	if jErr := json.Unmarshal([]byte(out), &decoded); jErr != nil {
		t.Fatalf("invalid JSON: %v\n%s", jErr, out)
	}
	for _, key := range []string{"serial", "product", "unlocked", "current_slot", "is_userspace", "has_slot", "partition_types", "partition_sizes"} {
		if _, ok := decoded[key]; !ok {
			t.Errorf("expected key %q in fastboot info JSON: %s", key, out)
		}
	}
}

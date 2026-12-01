package fastboot

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/A7E28/babe/internal/image"
)

func gkiDevice() *DeviceInfo {
	return &DeviceInfo{
		Serial:          "PIXEL1",
		Product:         "husky",
		Unlocked:        "yes",
		CurrentSlot:     "b",
		IsUserspace:     "no",
		MaxDownloadSize: "0x10000000",
		HasSlot:         map[string]bool{"boot": true, "init_boot": true, "vendor_boot": true},
		PartitionTypes:  map[string]string{"boot_b": "raw", "init_boot_b": "raw", "vendor_boot_b": "raw", "system_b": "ext4"},
		PartitionSizes:  map[string]uint64{"boot_b": 64 * 1024 * 1024, "init_boot_b": 8 * 1024 * 1024, "super": 8 * 1024 * 1024 * 1024},
		IsLogical:       map[string]bool{"system_b": true, "boot_b": false},
	}
}

func TestEvaluatePreflight_ValidCases(t *testing.T) {
	bootImg := &ImageInspection{
		FilePath: "boot.img",
		FileSize: 64 * 1024 * 1024,
		Format:   "android_boot",
		BootInfo: &structBootV4Kernel,
	}
	rep := EvaluatePreflight("PIXEL1", "boot", bootImg, gkiDevice(), nil)
	if !rep.Passed || rep.Status != PreflightPass || len(rep.Warnings) != 0 || rep.ResolvedPartition != "boot_b" || rep.TargetSlot != "b" {
		t.Fatalf("expected clean GKI boot pass, got %+v", rep)
	}

	// Sparse super.img > max-download-size must pass when unsparsed <= partition-size.
	sparseSuper := &ImageInspection{
		FilePath:      "super.img",
		FileSize:      3 * 1024 * 1024 * 1024,
		Format:        "android_sparse",
		IsSparse:      true,
		UnsparsedSize: 6 * 1024 * 1024 * 1024,
	}
	repSuper := EvaluatePreflight("PIXEL1", "super", sparseSuper, gkiDevice(), nil)
	if !repSuper.Passed || repSuper.Status != PreflightPass {
		t.Fatalf("expected sparse super.img pass, got %+v", repSuper)
	}

	// Legacy v2 boot image on older non-GKI A/B phone must pass with 0 warnings.
	legacyDev := &DeviceInfo{
		Serial:         "OP7",
		Unlocked:       "yes",
		CurrentSlot:    "a",
		SlotCount:      "2",
		HasSlot:        map[string]bool{"boot": true},
		PartitionSizes: map[string]uint64{"boot_a": 64 * 1024 * 1024},
	}
	v2Boot := &ImageInspection{
		FilePath: "boot.img",
		FileSize: 32 * 1024 * 1024,
		Format:   "android_boot",
		BootInfo: &structBootV2Kernel,
	}
	repV2 := EvaluatePreflight("OP7", "boot", v2Boot, legacyDev, nil)
	if !repV2.Passed || len(repV2.Warnings) != 0 || repV2.ResolvedPartition != "boot_a" {
		t.Fatalf("expected legacy A/B v2 boot clean pass, got %+v", repV2)
	}
}

func TestEvaluatePreflight_Blockers(t *testing.T) {
	validBoot := &ImageInspection{FilePath: "boot.img", FileSize: 1024 * 1024, Format: "android_boot", BootInfo: &structBootV4Kernel}

	// Locked bootloader
	lockedDev := gkiDevice()
	lockedDev.Unlocked = "no"
	rep := EvaluatePreflight("PIXEL1", "boot", validBoot, lockedDev, nil)
	if rep.Passed || rep.Status != PreflightBlock || !containsSub(rep.Blockers, "locked") {
		t.Errorf("expected locked bootloader blocker, got %+v", rep)
	}

	// Forbidden ZIP container
	zipImg := &ImageInspection{FilePath: "rom.zip", FileSize: 4096, Format: "zip", ContainerError: "file is a ZIP archive"}
	repZip := EvaluatePreflight("PIXEL1", "boot", zipImg, gkiDevice(), nil)
	if repZip.Passed || !containsSub(repZip.Blockers, "ZIP archive") {
		t.Errorf("expected ZIP blocker, got %+v", repZip)
	}

	// Partition size overflow (including sparse unsparsed overflow)
	oversizeSparse := &ImageInspection{FilePath: "init_boot.img", FileSize: 4 * 1024 * 1024, Format: "android_sparse", IsSparse: true, UnsparsedSize: 16 * 1024 * 1024}
	repOv := EvaluatePreflight("PIXEL1", "init_boot", oversizeSparse, gkiDevice(), nil)
	if repOv.Passed || !containsSub(repOv.Blockers, "exceeds partition") {
		t.Errorf("expected partition size overflow blocker, got %+v", repOv)
	}

	// Logical partition in bootloader mode vs fastbootd
	rawImg := &ImageInspection{FilePath: "system.img", FileSize: 1024, Format: "raw"}
	repLog := EvaluatePreflight("PIXEL1", "system", rawImg, gkiDevice(), nil)
	if repLog.Passed || !containsSub(repLog.Blockers, "fastbootd") {
		t.Errorf("expected logical partition fastbootd blocker, got %+v", repLog)
	}
	fdDev := gkiDevice()
	fdDev.IsUserspace = "yes"
	repFD := EvaluatePreflight("PIXEL1", "system", rawImg, fdDev, nil)
	if !repFD.Passed {
		t.Errorf("expected logical partition in fastbootd to pass, got %+v", repFD)
	}

	// Kernel boot.img flashed to init_boot
	repKernelToInit := EvaluatePreflight("PIXEL1", "init_boot", validBoot, gkiDevice(), nil)
	if repKernelToInit.Passed || !containsSub(repKernelToInit.Blockers, "ramdisk-only") {
		t.Errorf("expected kernel->init_boot blocker, got %+v", repKernelToInit)
	}

	// Ramdisk-only init_boot.img flashed to boot on init_boot device
	ramdiskOnly := &ImageInspection{FilePath: "init_boot.img", FileSize: 8 * 1024 * 1024, Format: "android_boot", BootInfo: &structBootV4Ramdisk}
	repRamToBoot := EvaluatePreflight("PIXEL1", "boot", ramdiskOnly, gkiDevice(), nil)
	if repRamToBoot.Passed || !containsSub(repRamToBoot.Blockers, "init_boot") {
		t.Errorf("expected ramdisk-only->boot blocker, got %+v", repRamToBoot)
	}

	// vendor_boot magic mismatch
	repVB := EvaluatePreflight("PIXEL1", "vendor_boot", validBoot, gkiDevice(), nil)
	if repVB.Passed || !containsSub(repVB.Blockers, "VNDRBOOT") {
		t.Errorf("expected vendor_boot magic blocker, got %+v", repVB)
	}
	vbImg := &ImageInspection{FilePath: "vendor_boot.img", FileSize: 1024, Format: "vendor_boot", VendorBootVer: 4}
	if !EvaluatePreflight("PIXEL1", "vendor_boot", vbImg, gkiDevice(), nil).Passed {
		t.Errorf("expected valid vendor_boot to pass")
	}
}

func TestEvaluatePreflight_WarningsAndSlotResolution(t *testing.T) {
	// getvar failure degrades gracefully to warnings, still passes valid local boot.img
	validBoot := &ImageInspection{FilePath: "boot.img", FileSize: 1024 * 1024, Format: "android_boot", BootInfo: &structBootV4Kernel}
	repErr := EvaluatePreflight("MTK1", "boot", validBoot, nil, errors.New("getvar failed"))
	if !repErr.Passed || repErr.Status != PreflightWarn || !containsSub(repErr.Warnings, "getvar all") {
		t.Errorf("expected graceful degradation warning, got %+v", repErr)
	}

	// Explicit slot boot_a stays boot_a even when current-slot is b
	repSlot := EvaluatePreflight("PIXEL1", "boot_a", validBoot, gkiDevice(), nil)
	if repSlot.ResolvedPartition != "boot_a" || repSlot.TargetSlot != "a" {
		t.Errorf("expected explicit boot_a, got resolved=%q slot=%q", repSlot.ResolvedPartition, repSlot.TargetSlot)
	}

	// v2 header on GKI device -> warning
	v2Boot := &ImageInspection{FilePath: "boot.img", FileSize: 1024 * 1024, Format: "android_boot", BootInfo: &structBootV2Kernel}
	repGKIWarn := EvaluatePreflight("PIXEL1", "boot", v2Boot, gkiDevice(), nil)
	if !repGKIWarn.Passed || !containsSub(repGKIWarn.Warnings, "legacy boot header v2") {
		t.Errorf("expected v2-on-GKI warning, got %+v", repGKIWarn)
	}

	// Bootloader partition in fastbootd + missing partition from partition table
	fdDev := gkiDevice()
	fdDev.IsUserspace = "yes"
	rawImg := &ImageInspection{FilePath: "bootloader.img", FileSize: 1024, Format: "raw"}
	repBL := EvaluatePreflight("PIXEL1", "bootloader", rawImg, fdDev, nil)
	if !repBL.Passed || !containsSub(repBL.Warnings, "fastbootd") || !containsSub(repBL.Warnings, "partition table") {
		t.Errorf("expected fastbootd + missing-partition warnings, got %+v", repBL)
	}
}

func TestPreflightFlashCheck_SwappedArgsHint(t *testing.T) {
	imgPath := writeTempBytes(t, "boot.img", makeTestBootImg(4, 1024, 0))
	c := NewClient()
	_, err := c.PreflightFlashCheck(context.Background(), "SER", imgPath, "boot")
	if err == nil || !strings.Contains(err.Error(), "did you swap") {
		t.Errorf("expected swapped arguments hint, got %v", err)
	}
}

func TestEvaluatePreflight_SparseBootAndUppercaseUnslotted(t *testing.T) {
	// Sparse boot.img with ANDROID! inner header must pass cleanly.
	sparseBoot := &ImageInspection{
		FilePath:      "boot_sparse.img",
		FileSize:      4 * 1024 * 1024,
		Format:        "android_sparse",
		InnerFormat:   "android_boot",
		IsSparse:      true,
		UnsparsedSize: 64 * 1024 * 1024,
		BootInfo:      &structBootV4Kernel,
	}
	rep := EvaluatePreflight("PIXEL1", "boot", sparseBoot, gkiDevice(), nil)
	if !rep.Passed || rep.Status != PreflightPass {
		t.Errorf("expected sparse boot.img to pass, got %+v", rep)
	}

	// Sparse raw image (e.g. system.img) flashed to boot must still block.
	sparseRaw := &ImageInspection{
		FilePath:      "system.img",
		FileSize:      1024 * 1024,
		Format:        "android_sparse",
		InnerFormat:   "raw",
		IsSparse:      true,
		UnsparsedSize: 4096,
	}
	repRawBoot := EvaluatePreflight("PIXEL1", "boot", sparseRaw, gkiDevice(), nil)
	if repRawBoot.Passed || !containsSub(repRawBoot.Blockers, "ANDROID!") {
		t.Errorf("expected sparse raw->boot to block, got %+v", repRawBoot)
	}

	// Sparse DONT_CARE leading chunk on boot degrades to a warning, not false magic blocker.
	sparseUnknown := &ImageInspection{
		FilePath:      "boot_dc.img",
		FileSize:      1024 * 1024,
		Format:        "android_sparse",
		InnerFormat:   "unknown",
		IsSparse:      true,
		UnsparsedSize: 4096,
	}
	repUnknown := EvaluatePreflight("PIXEL1", "boot", sparseUnknown, gkiDevice(), nil)
	if !repUnknown.Passed || !containsSub(repUnknown.Warnings, "non-raw leading chunk") {
		t.Errorf("expected sparse unknown->boot warning, got %+v", repUnknown)
	}

	// Uppercase unslotted partition name must still trigger partition-size overflow.
	oversizeSuper := &ImageInspection{FilePath: "super.img", FileSize: 9 * 1024 * 1024 * 1024, Format: "raw"}
	repSuper := EvaluatePreflight("PIXEL1", "SUPER", oversizeSuper, gkiDevice(), nil)
	if repSuper.Passed || repSuper.ResolvedPartition != "super" || !containsSub(repSuper.Blockers, "exceeds partition") {
		t.Errorf("expected uppercase SUPER overflow blocker, got %+v", repSuper)
	}
}

var (
	structBootV4Kernel  = image.BootImageInfo{HeaderVersion: 4, KernelSize: 16000000, RamdiskSize: 0}
	structBootV4Ramdisk = image.BootImageInfo{HeaderVersion: 4, KernelSize: 0, RamdiskSize: 8000000}
	structBootV2Kernel  = image.BootImageInfo{HeaderVersion: 2, KernelSize: 16000000, RamdiskSize: 4000000}
)

func containsSub(list []string, sub string) bool {
	for _, item := range list {
		if strings.Contains(item, sub) {
			return true
		}
	}
	return false
}

package fastboot

import (
	"fmt"
	"strings"
)

var bootloaderModePartitions = map[string]bool{
	"bootloader": true, "radio": true, "xbl": true, "xbl_config": true,
	"abl": true, "tz": true, "hyp": true, "rpm": true, "sbl1": true, "preloader": true,
}

func evaluateDeviceRules(report *PreflightReport, img *ImageInspection, dev *DeviceInfo) {
	if report.LockState == "locked" {
		report.Blockers = append(report.Blockers, "bootloader is locked; unlock the bootloader before flashing")
	}
	if dev == nil {
		return
	}

	if partSize := lookupPartitionSize(dev, report.ResolvedPartition, report.BasePartition); partSize > 0 {
		report.PartitionSize = partSize
		if img != nil {
			effectiveSize := uint64(img.FileSize)
			if img.IsSparse && img.UnsparsedSize > 0 {
				effectiveSize = img.UnsparsedSize
			}
			if effectiveSize > partSize {
				report.Blockers = append(report.Blockers, fmt.Sprintf(
					"image size (%s) exceeds partition %q size (%s)",
					formatByteSize(effectiveSize), report.ResolvedPartition, formatByteSize(partSize),
				))
			}
		}
	}

	if report.Mode == "bootloader" && (dev.IsLogical[report.ResolvedPartition] || dev.IsLogical[report.BasePartition]) {
		report.Blockers = append(report.Blockers, fmt.Sprintf(
			"partition %q is a dynamic logical partition and must be flashed in fastbootd mode (run: fastboot reboot fastboot)",
			report.ResolvedPartition,
		))
	}
	if report.Mode == "fastbootd" && bootloaderModePartitions[report.BasePartition] {
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"device is in fastbootd mode; %q typically requires bootloader mode (fastboot reboot bootloader)",
			report.BasePartition,
		))
	}
	if dev.HasPartitionTable() && !partitionKnownOnDevice(dev, report.ResolvedPartition, report.BasePartition) {
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"partition %q was not reported in device partition table; verify the partition name",
			report.ResolvedPartition,
		))
	}
}

func evaluateImageRules(report *PreflightReport, img *ImageInspection, dev *DeviceInfo) {
	if img == nil {
		return
	}
	if img.ContainerError != "" {
		report.Blockers = append(report.Blockers, img.ContainerError)
		return
	}

	base := report.BasePartition
	headerFormat := img.Format
	if img.IsSparse && img.InnerFormat != "" {
		headerFormat = img.InnerFormat
	}
	switch base {
	case "boot", "init_boot", "recovery":
		if img.IsSparse && (img.InnerFormat == "" || img.InnerFormat == "unknown") {
			report.Warnings = append(report.Warnings, fmt.Sprintf("image is Android sparse with a non-raw leading chunk; skipping %q header magic verification", base))
			return
		}
		if headerFormat == "vendor_boot" {
			report.Blockers = append(report.Blockers, fmt.Sprintf("image has VNDRBOOT magic (vendor_boot image), cannot flash to %q", base))
			return
		}
		if headerFormat != "android_boot" {
			report.Blockers = append(report.Blockers, fmt.Sprintf("image is missing Android boot header magic (ANDROID!) required for %q", base))
			return
		}
		if img.BootInfo == nil {
			return
		}
		if base == "init_boot" && img.BootInfo.KernelSize > 0 {
			report.Blockers = append(report.Blockers, fmt.Sprintf(
				"image contains a kernel (%d bytes); init_boot is ramdisk-only on GKI devices (did you mean 'boot'?)",
				img.BootInfo.KernelSize,
			))
		}
		if base == "boot" && img.BootInfo.KernelSize == 0 && img.BootInfo.RamdiskSize > 0 {
			if dev != nil && dev.HasPartitionPrefix("init_boot") {
				report.Blockers = append(report.Blockers, "image has no kernel (ramdisk-only) and device exposes init_boot; did you mean to flash 'init_boot'?")
			} else {
				report.Warnings = append(report.Warnings, "image has no kernel (ramdisk-only); verify that 'boot' is the intended target partition")
			}
		}
		if (base == "boot" || base == "init_boot") && img.BootInfo.HeaderVersion < 3 && dev != nil &&
			(dev.HasPartitionPrefix("vendor_boot") || dev.HasPartitionPrefix("init_boot")) {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"image uses legacy boot header v%d, but device exposes GKI partitions (expected v3/v4)",
				img.BootInfo.HeaderVersion,
			))
		}
	case "vendor_boot":
		if img.IsSparse && (img.InnerFormat == "" || img.InnerFormat == "unknown") {
			report.Warnings = append(report.Warnings, "image is Android sparse with a non-raw leading chunk; skipping vendor_boot header magic verification")
			return
		}
		if headerFormat == "android_boot" {
			report.Blockers = append(report.Blockers, "image has ANDROID! magic (boot/init_boot image), expected VNDRBOOT for vendor_boot")
		} else if headerFormat != "vendor_boot" {
			report.Blockers = append(report.Blockers, "image is missing VNDRBOOT header magic required for vendor_boot")
		}
	}
}

func splitPartitionSlot(partition string) (string, string) {
	lower := strings.ToLower(strings.TrimSpace(partition))
	for _, slot := range []string{"a", "b"} {
		suffix := "_" + slot
		if strings.HasSuffix(lower, suffix) && len(lower) > len(suffix) {
			return strings.TrimSuffix(lower, suffix), slot
		}
	}
	return lower, ""
}

func resolveTargetPartition(partition, basePart, explicitSlot string, dev *DeviceInfo) (string, string) {
	if explicitSlot != "" {
		return basePart + "_" + explicitSlot, explicitSlot
	}
	if dev != nil && (dev.CurrentSlot == "a" || dev.CurrentSlot == "b") {
		if hasSlot, ok := dev.HasSlot[basePart]; ok {
			if hasSlot {
				return basePart + "_" + dev.CurrentSlot, dev.CurrentSlot
			}
			return basePart, ""
		}
		slotted := basePart + "_" + dev.CurrentSlot
		if _, ok := dev.PartitionTypes[slotted]; ok {
			return slotted, dev.CurrentSlot
		}
		if _, ok := dev.PartitionSizes[slotted]; ok {
			return slotted, dev.CurrentSlot
		}
	}
	return basePart, ""
}

func lookupPartitionSize(dev *DeviceInfo, resolved, base string) uint64 {
	resolved = strings.ToLower(resolved)
	if sz := dev.PartitionSizes[resolved]; sz > 0 {
		return sz
	}
	if resolved == base {
		return dev.PartitionSizes[base]
	}
	return 0
}

func partitionKnownOnDevice(dev *DeviceInfo, resolved, base string) bool {
	resolved = strings.ToLower(resolved)
	if _, ok := dev.PartitionTypes[resolved]; ok {
		return true
	}
	if _, ok := dev.PartitionSizes[resolved]; ok {
		return true
	}
	if _, ok := dev.HasSlot[base]; ok {
		return true
	}
	if _, ok := dev.PartitionTypes[base]; ok {
		return true
	}
	_, ok := dev.PartitionSizes[base]
	return ok
}

func formatByteSize(b uint64) string {
	const mib = 1024 * 1024
	if b >= mib {
		return fmt.Sprintf("%.2f MiB (%d bytes)", float64(b)/mib, b)
	}
	return fmt.Sprintf("%d bytes", b)
}

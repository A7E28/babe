package fastboot

import (
	"testing"
)

func TestParseGetvarAll_PixelAndGKI(t *testing.T) {
	raw := `(bootloader) product: husky
(bootloader) version-bootloader: ripcurrent-14.4-11429210
(bootloader) unlocked: yes
(bootloader) current-slot: b
(bootloader) slot-count: 2
(bootloader) is-userspace: no
(bootloader) has-slot:boot: yes
(bootloader) has-slot:init_boot: yes
(bootloader) has-slot:super: no
(bootloader) partition-type:boot_b: raw
(bootloader) partition-size:boot_b: 0x04000000
(bootloader) partition-type:system_b: ext4
(bootloader) is-logical:system_b: yes
(bootloader) is-logical:boot_b: no
all: Done!!
Finished. Total time: 0.025s`

	info := ParseGetvarAll(raw, "SER123")
	if info.LockState() != "unlocked" {
		t.Errorf("LockState() = %q, want unlocked", info.LockState())
	}
	if info.FastbootMode() != "bootloader" {
		t.Errorf("FastbootMode() = %q, want bootloader", info.FastbootMode())
	}
	if info.CurrentSlot != "b" {
		t.Errorf("CurrentSlot = %q, want b", info.CurrentSlot)
	}
	if !info.HasSlot["boot"] || !info.HasSlot["init_boot"] || info.HasSlot["super"] {
		t.Errorf("unexpected HasSlot map: %+v", info.HasSlot)
	}
	if info.PartitionTypes["boot_b"] != "raw" {
		t.Errorf("PartitionTypes[boot_b] = %q, want raw", info.PartitionTypes["boot_b"])
	}
	if info.PartitionSizes["boot_b"] != 0x04000000 {
		t.Errorf("PartitionSizes[boot_b] = %#x, want 0x04000000", info.PartitionSizes["boot_b"])
	}
	if !info.IsLogical["system_b"] || info.IsLogical["boot_b"] {
		t.Errorf("unexpected IsLogical map: %+v", info.IsLogical)
	}
	if !info.HasPartitionPrefix("init_boot") {
		t.Errorf("expected HasPartitionPrefix(init_boot) to be true")
	}
}

func TestParseGetvarAll_OnePlusUnderscoreSlot(t *testing.T) {
	raw := "(bootloader) product: kebab\r\n(bootloader) unlocked: yes\r\n(bootloader) current-slot: _a\r\n"
	info := ParseGetvarAll(raw, "OP1")
	if info.CurrentSlot != "a" {
		t.Errorf("CurrentSlot = %q, want a (stripped leading underscore)", info.CurrentSlot)
	}
}

func TestParseGetvarAll_MotorolaColonsAndSecureState(t *testing.T) {
	raw := `(bootloader) version-bootloader: MBM-3.0-guam-12:34:56
(bootloader) bt-mac: AA:BB:CC:DD:EE:FF
(bootloader) securestate: oem_locked
(bootloader) is-userspace: yes
(bootloader) partition-size:boot_a: 4000000
OKAY`

	info := ParseGetvarAll(raw, "MOTO1")
	if info.BootloaderVersion != "MBM-3.0-guam-12:34:56" {
		t.Errorf("BootloaderVersion = %q, want colons preserved", info.BootloaderVersion)
	}
	if info.LockState() != "locked" {
		t.Errorf("LockState() = %q, want locked", info.LockState())
	}
	if info.FastbootMode() != "fastbootd" {
		t.Errorf("FastbootMode() = %q, want fastbootd", info.FastbootMode())
	}
	if info.PartitionSizes["boot_a"] != 0x4000000 {
		t.Errorf("PartitionSizes[boot_a] = %#x, want 0x4000000", info.PartitionSizes["boot_a"])
	}

	rawUnlocked := "INFO securestate: flashing_unlocked\n"
	info2 := ParseGetvarAll(rawUnlocked, "MOTO2")
	if info2.LockState() != "unlocked" {
		t.Errorf("LockState() = %q, want unlocked", info2.LockState())
	}
}

func TestParseGetvarAll_MinimalMediaTek(t *testing.T) {
	raw := "(bootloader) product: mt6789\nFAILED (remote: unknown command)\n"
	info := ParseGetvarAll(raw, "MTK1")
	if !info.HasAnyData() {
		t.Errorf("expected HasAnyData() = true")
	}
	if info.LockState() != "unknown" {
		t.Errorf("LockState() = %q, want unknown", info.LockState())
	}
	if info.FastbootMode() != "unknown" {
		t.Errorf("FastbootMode() = %q, want unknown", info.FastbootMode())
	}
	if info.HasSlot != nil || info.PartitionTypes != nil || info.PartitionSizes != nil || info.IsLogical != nil {
		t.Errorf("expected nil maps when absent for omitempty JSON cleanliness")
	}

	empty := ParseGetvarAll("FAILED (remote: GetVar Variable Not found)\n", "MTK2")
	if empty.HasAnyData() {
		t.Errorf("expected HasAnyData() = false on error-only output")
	}
}

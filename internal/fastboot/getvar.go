package fastboot

import (
	"strconv"
	"strings"
)

type DeviceInfo struct {
	Serial            string            `json:"serial"`
	Product           string            `json:"product,omitempty"`
	BootloaderVersion string            `json:"bootloader_version,omitempty"`
	BasebandVersion   string            `json:"baseband_version,omitempty"`
	SerialNumber      string            `json:"serial_number,omitempty"`
	Secure            string            `json:"secure,omitempty"`
	Unlocked          string            `json:"unlocked,omitempty"`
	SecureState       string            `json:"secure_state,omitempty"`
	CurrentSlot       string            `json:"current_slot,omitempty"`
	SlotCount         string            `json:"slot_count,omitempty"`
	MaxDownloadSize   string            `json:"max_download_size,omitempty"`
	IsUserspace       string            `json:"is_userspace,omitempty"`
	HasSlot           map[string]bool   `json:"has_slot,omitempty"`
	PartitionTypes    map[string]string `json:"partition_types,omitempty"`
	PartitionSizes    map[string]uint64 `json:"partition_sizes,omitempty"`
	IsLogical         map[string]bool   `json:"is_logical,omitempty"`
}

func (d *DeviceInfo) LockState() string {
	if d == nil {
		return "unknown"
	}
	if b, ok := parseFastbootBool(d.Unlocked); ok {
		if b {
			return "unlocked"
		}
		return "locked"
	}
	state := strings.ToLower(strings.TrimSpace(d.SecureState))
	if state != "" {
		if strings.Contains(state, "unlocked") {
			return "unlocked"
		}
		if strings.Contains(state, "locked") {
			return "locked"
		}
	}
	return "unknown"
}

func (d *DeviceInfo) FastbootMode() string {
	if d == nil {
		return "unknown"
	}
	if b, ok := parseFastbootBool(d.IsUserspace); ok {
		if b {
			return "fastbootd"
		}
		return "bootloader"
	}
	return "unknown"
}

func (d *DeviceInfo) HasPartitionPrefix(base string) bool {
	if d == nil || base == "" {
		return false
	}
	if _, ok := d.HasSlot[base]; ok {
		return true
	}
	for _, candidate := range []string{base, base + "_a", base + "_b"} {
		if _, ok := d.PartitionTypes[candidate]; ok {
			return true
		}
		if _, ok := d.PartitionSizes[candidate]; ok {
			return true
		}
	}
	return false
}

func (d *DeviceInfo) HasPartitionTable() bool {
	return d != nil && (len(d.PartitionTypes) > 0 || len(d.PartitionSizes) > 0)
}

func (d *DeviceInfo) HasAnyData() bool {
	if d == nil {
		return false
	}
	return d.Product != "" || d.BootloaderVersion != "" || d.BasebandVersion != "" ||
		d.SerialNumber != "" || d.Secure != "" || d.Unlocked != "" || d.SecureState != "" ||
		d.CurrentSlot != "" || d.SlotCount != "" || d.MaxDownloadSize != "" || d.IsUserspace != "" ||
		len(d.HasSlot) > 0 || len(d.PartitionTypes) > 0 || len(d.PartitionSizes) > 0 || len(d.IsLogical) > 0
}

var colonKeyPrefixes = []string{
	"has-slot:",
	"partition-type:",
	"partition-size:",
	"is-logical:",
	"slot-successful:",
	"slot-unbootable:",
	"slot-retry-count:",
}

func ParseGetvarAll(output, serial string) *DeviceInfo {
	info := &DeviceInfo{Serial: serial}
	vars := make(map[string]string)

	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "(bootloader)") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "(bootloader)"))
		} else if strings.HasPrefix(line, "INFO") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "INFO"))
		}
		lower := strings.ToLower(line)
		if line == "" || strings.HasPrefix(lower, "finished.") || strings.HasPrefix(lower, "total time:") ||
			strings.HasPrefix(lower, "okay") || strings.HasPrefix(lower, "failed") || strings.HasPrefix(lower, "all:") {
			continue
		}

		k, v, ok := splitGetvarLine(line)
		if !ok || k == "" || v == "" {
			continue
		}
		switch {
		case strings.HasPrefix(k, "has-slot:"):
			part := strings.TrimPrefix(k, "has-slot:")
			if b, ok := parseFastbootBool(v); ok && part != "" {
				if info.HasSlot == nil {
					info.HasSlot = make(map[string]bool)
				}
				info.HasSlot[part] = b
			}
		case strings.HasPrefix(k, "partition-type:"):
			part := strings.TrimPrefix(k, "partition-type:")
			if part != "" {
				if info.PartitionTypes == nil {
					info.PartitionTypes = make(map[string]string)
				}
				info.PartitionTypes[part] = strings.ToLower(v)
			}
		case strings.HasPrefix(k, "partition-size:"):
			part := strings.TrimPrefix(k, "partition-size:")
			if sz, ok := parseFastbootHexUint64(v); ok && part != "" {
				if info.PartitionSizes == nil {
					info.PartitionSizes = make(map[string]uint64)
				}
				info.PartitionSizes[part] = sz
			}
		case strings.HasPrefix(k, "is-logical:"):
			part := strings.TrimPrefix(k, "is-logical:")
			if b, ok := parseFastbootBool(v); ok && part != "" {
				if info.IsLogical == nil {
					info.IsLogical = make(map[string]bool)
				}
				info.IsLogical[part] = b
			}
		default:
			vars[k] = v
		}
	}

	info.Product = vars["product"]
	info.BootloaderVersion = vars["version-bootloader"]
	info.BasebandVersion = vars["version-baseband"]
	info.SerialNumber = vars["serialno"]
	info.Secure = vars["secure"]
	info.Unlocked = vars["unlocked"]
	info.SecureState = vars["securestate"]
	info.CurrentSlot = normalizeSlot(vars["current-slot"])
	info.SlotCount = vars["slot-count"]
	info.MaxDownloadSize = vars["max-download-size"]
	info.IsUserspace = vars["is-userspace"]
	return info
}

func splitGetvarLine(line string) (string, string, bool) {
	lower := strings.ToLower(line)
	for _, prefix := range colonKeyPrefixes {
		if strings.HasPrefix(lower, prefix) {
			rest := line[len(prefix):]
			idx := strings.IndexByte(rest, ':')
			if idx == -1 {
				return "", "", false
			}
			k := strings.ToLower(strings.TrimSpace(line[:len(prefix)+idx]))
			v := strings.TrimSpace(line[len(prefix)+idx+1:])
			return k, v, true
		}
	}
	idx := strings.IndexByte(line, ':')
	if idx == -1 {
		return "", "", false
	}
	k := strings.ToLower(strings.TrimSpace(line[:idx]))
	v := strings.TrimSpace(line[idx+1:])
	return k, v, true
}

func normalizeSlot(v string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(v)), "_")
}

func parseFastbootBool(v string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "yes", "true", "1":
		return true, true
	case "no", "false", "0":
		return false, true
	default:
		return false, false
	}
}

func parseFastbootHexUint64(v string) (uint64, bool) {
	clean := strings.TrimSpace(v)
	clean = strings.TrimPrefix(strings.TrimPrefix(clean, "0x"), "0X")
	if clean == "" {
		return 0, false
	}
	n, err := strconv.ParseUint(clean, 16, 64)
	return n, err == nil
}

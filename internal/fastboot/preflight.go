package fastboot

import (
	"context"
	"fmt"
	"os"
	"strings"
)

type PreflightStatus string

const (
	PreflightPass  PreflightStatus = "pass"
	PreflightWarn  PreflightStatus = "warn"
	PreflightBlock PreflightStatus = "block"
)

type PreflightReport struct {
	Serial            string           `json:"serial"`
	Product           string           `json:"product,omitempty"`
	Mode              string           `json:"mode,omitempty"`
	LockState         string           `json:"lock_state"`
	RequestedPart     string           `json:"requested_partition"`
	BasePartition     string           `json:"base_partition"`
	TargetSlot        string           `json:"target_slot,omitempty"`
	ResolvedPartition string           `json:"resolved_partition"`
	PartitionSize     uint64           `json:"partition_size,omitempty"`
	Image             *ImageInspection `json:"image,omitempty"`
	Blockers          []string         `json:"blockers"`
	Warnings          []string         `json:"warnings"`
	Status            PreflightStatus  `json:"status"`
	Passed            bool             `json:"passed"`
	Forced            bool             `json:"forced,omitempty"`
}

func (c *Client) PreflightFlashCheck(ctx context.Context, serial, partition, imgPath string) (*PreflightReport, error) {
	partition = strings.TrimSpace(partition)
	if partition == "" {
		return nil, fmt.Errorf("partition name is required")
	}
	if _, err := os.Stat(imgPath); err != nil {
		if partInfo, pErr := os.Stat(partition); pErr == nil && !partInfo.IsDir() {
			return nil, fmt.Errorf("image file %q not found (did you swap <partition> and <image>?): %w", imgPath, err)
		}
		return nil, fmt.Errorf("stat image file: %w", err)
	}

	img, err := InspectFlashImage(imgPath)
	if err != nil {
		return nil, err
	}

	dev, getvarErr := c.GetDeviceInfo(ctx, serial)
	if getvarErr != nil {
		dev = nil
	}
	return EvaluatePreflight(serial, partition, img, dev, getvarErr), nil
}

func EvaluatePreflight(serial, partition string, img *ImageInspection, dev *DeviceInfo, getvarErr error) *PreflightReport {
	basePart, explicitSlot := splitPartitionSlot(partition)
	resolvedPart, targetSlot := resolveTargetPartition(partition, basePart, explicitSlot, dev)

	report := &PreflightReport{
		Serial:            serial,
		LockState:         "unknown",
		RequestedPart:     partition,
		BasePartition:     basePart,
		TargetSlot:        targetSlot,
		ResolvedPartition: resolvedPart,
		Image:             img,
		Blockers:          []string{},
		Warnings:          []string{},
	}

	if dev != nil {
		report.Product = dev.Product
		report.LockState = dev.LockState()
		if mode := dev.FastbootMode(); mode != "unknown" {
			report.Mode = mode
		}
	}

	if getvarErr != nil {
		report.Warnings = append(report.Warnings, "device bootloader did not respond to 'getvar all'; device-side safety checks skipped")
	} else if dev != nil && report.LockState == "unknown" {
		report.Warnings = append(report.Warnings, "bootloader lock state not reported by device; ensure bootloader is unlocked")
	}

	evaluateDeviceRules(report, img, dev)
	evaluateImageRules(report, img, dev)

	report.Passed = len(report.Blockers) == 0
	switch {
	case len(report.Blockers) > 0:
		report.Status = PreflightBlock
	case len(report.Warnings) > 0:
		report.Status = PreflightWarn
	default:
		report.Status = PreflightPass
	}
	return report
}

package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCLI_FlagAndAliasRegressions(t *testing.T) {
	invalidCases := [][]string{
		{"update", "--check"},
		{"update", "-c"},
		{"update", "--force"},
		{"update", "tools", "--force", "--check"},
		{"update", "self", "--force", "--check"},
		{"update", "--tools", "--force", "--check"},
		{"tools", "update", "--force", "--check"},
		{"tools", "setup", "--force", "--status"},
		{"setup", "--force", "--status"},
		{"install", "self", "-s", "abc"},
		{"install", "-s", "abc"},
		{"device", "-s", "abc"},
		{"device", "list", "-s", "abc"},
		{"fastboot", "-s", "abc"},
		{"fastboot", "devices", "-s", "abc"},
		{"apk", "-s", "abc"},
		{"apk", "inspect", "a.apk", "-s", "abc"},
		{"apk", "pull", "com.example.app", "./dir1", "-o", "./dir2"},
		{"pull-apk", "com.example.app", "./dir1", "-o", "./dir2"},
	}

	for _, args := range invalidCases {
		out, errOut, err := runCLIWithBuffers(args...)
		if err == nil {
			t.Errorf("expected error for %v, got nil", args)
		}
		if out != "" {
			t.Errorf("expected empty stdout on error for %v, got %q", args, out)
		}
		if !strings.Contains(errOut, "[ERROR]") {
			t.Errorf("expected [ERROR] on stderr for %v, got %q", args, errOut)
		}
	}

	validHelpCases := [][]string{
		{"devices", "info", "--help"},
		{"tools", "update", "--help"},
		{"tools", "setup", "--help"},
	}
	for _, args := range validHelpCases {
		out, errOut, err := runCLIWithBuffers(args...)
		if err != nil {
			t.Errorf("expected nil error for %v, got %v (stderr: %s)", args, err, errOut)
		}
		if out == "" {
			t.Errorf("expected non-empty help output for %v", args)
		}
	}
}

func TestRenderToolsUpdateResult(t *testing.T) {
	installedTrue := true
	installedFalse := false

	cases := []struct {
		name         string
		report       *updateReport
		wasInPath    bool
		wantContains []string
	}{
		{
			name: "updated version transition with existing PATH",
			report: &updateReport{
				Target:         "tools",
				Installed:      &installedTrue,
				CurrentVersion: "35.0.2",
				LatestVersion:  "36.0.0",
				Updated:        true,
				Path:           `C:\Users\test\AppData\Local\babe\platform-tools`,
			},
			wasInPath: true,
			wantContains: []string{
				"Platform-tools updated: v35.0.2 -> v36.0.0",
				`Path: C:\Users\test\AppData\Local\babe\platform-tools`,
				"System PATH already configured.",
			},
		},
		{
			name: "fresh install updates PATH",
			report: &updateReport{
				Target:        "tools",
				Installed:     &installedFalse,
				LatestVersion: "36.0.0",
				Updated:       true,
				Path:          "/home/test/.local/share/babe/platform-tools",
			},
			wasInPath: false,
			wantContains: []string{
				"Platform-tools v36.0.0 installed.",
				"Path: /home/test/.local/share/babe/platform-tools",
				"System PATH environment updated.",
			},
		},
		{
			name: "force reinstall same version",
			report: &updateReport{
				Target:         "tools",
				Installed:      &installedTrue,
				CurrentVersion: "36.0.0",
				LatestVersion:  "36.0.0",
				Updated:        true,
				Path:           "/opt/platform-tools",
			},
			wasInPath: true,
			wantContains: []string{
				"Platform-tools reinstalled: v36.0.0",
				"Path: /opt/platform-tools",
				"System PATH already configured.",
			},
		},
		{
			name: "fallback without latest version",
			report: &updateReport{
				Target:  "tools",
				Updated: true,
				Path:    "/opt/platform-tools",
			},
			wasInPath: false,
			wantContains: []string{
				"Platform-tools installed.",
				"Path: /opt/platform-tools",
				"System PATH environment updated.",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			renderToolsUpdateResult(&buf, tc.report, tc.wasInPath)
			got := buf.String()
			for _, want := range tc.wantContains {
				if !strings.Contains(got, want) {
					t.Errorf("output missing %q\ngot:\n%s", want, got)
				}
			}
		})
	}
}

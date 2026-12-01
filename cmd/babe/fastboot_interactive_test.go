package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type stubPlatformManager struct {
	pickedFile string
}

func (s stubPlatformManager) GetDefaultInstallDir() (string, error) { return "", nil }
func (s stubPlatformManager) GetBabeBinDir() (string, error)        { return "", nil }
func (s stubPlatformManager) IsInPath(dir string) (bool, error)     { return false, nil }
func (s stubPlatformManager) AddToPath(dir string) error            { return nil }
func (s stubPlatformManager) RemoveFromPath(dir string) error       { return nil }
func (s stubPlatformManager) OpenFilePicker(title string) (string, error) {
	return s.pickedFile, nil
}

func TestRunInteractiveFastbootFlash_ConfirmAndForce(t *testing.T) {
	fb, dir, markerPath := setupFastbootStub(t, gkiGetvarFixture)
	validBoot := writeValidBootImage(t, dir)
	badZip := filepath.Join(dir, "bad.zip")
	if err := os.WriteFile(badZip, []byte("PK\x03\x04bad"), 0644); err != nil {
		t.Fatalf("write bad.zip: %v", err)
	}

	// 1. Valid image + 'n' cancellation -> flash NOT invoked.
	reader := bufio.NewReader(strings.NewReader("boot\nn\n"))
	runInteractiveFastbootFlash(fb, stubPlatformManager{pickedFile: validBoot}, reader)
	if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
		t.Fatalf("expected flash to be cancelled on 'n'")
	}

	// 2. Blocked image + 'y' (not 'FORCE') -> flash aborted.
	reader = bufio.NewReader(strings.NewReader("boot\ny\n"))
	runInteractiveFastbootFlash(fb, stubPlatformManager{pickedFile: badZip}, reader)
	if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
		t.Fatalf("expected blocked flash to require exact FORCE confirmation")
	}

	// 3. Blocked image + exact 'FORCE' -> flash invoked.
	reader = bufio.NewReader(strings.NewReader("boot\nFORCE\n"))
	runInteractiveFastbootFlash(fb, stubPlatformManager{pickedFile: badZip}, reader)
	if _, err := os.Stat(markerPath); err != nil {
		t.Fatalf("expected blocked flash to proceed on exact FORCE, got %v", err)
	}
}

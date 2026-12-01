package fastboot

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func writeTempBytes(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return p
}

func makeTestBootImg(headerVer, kernelSize, ramdiskSize uint32) []byte {
	buf := make([]byte, 2048)
	copy(buf[0:8], []byte("ANDROID!"))
	binary.LittleEndian.PutUint32(buf[8:12], kernelSize)
	if headerVer >= 3 {
		binary.LittleEndian.PutUint32(buf[12:16], ramdiskSize)
	} else {
		binary.LittleEndian.PutUint32(buf[16:20], ramdiskSize)
		binary.LittleEndian.PutUint32(buf[36:40], 4096)
	}
	binary.LittleEndian.PutUint32(buf[40:44], headerVer)
	return buf
}

func TestInspectFlashImage_BootAndVendorBoot(t *testing.T) {
	bootPath := writeTempBytes(t, "boot.img", makeTestBootImg(4, 2000000, 0))
	insp, err := InspectFlashImage(bootPath)
	if err != nil {
		t.Fatalf("InspectFlashImage(boot): %v", err)
	}
	if insp.Format != "android_boot" || insp.BootInfo == nil || insp.BootInfo.HeaderVersion != 4 {
		t.Errorf("unexpected boot inspection: %+v", insp)
	}

	vb := make([]byte, 64)
	copy(vb[0:8], []byte("VNDRBOOT"))
	binary.LittleEndian.PutUint32(vb[8:12], 4)
	vbPath := writeTempBytes(t, "vendor_boot.img", vb)
	vbInsp, err := InspectFlashImage(vbPath)
	if err != nil {
		t.Fatalf("InspectFlashImage(vendor_boot): %v", err)
	}
	if vbInsp.Format != "vendor_boot" || vbInsp.VendorBootVer != 4 {
		t.Errorf("unexpected vendor_boot inspection: %+v", vbInsp)
	}
}

func TestInspectFlashImage_SparseAndOverflow(t *testing.T) {
	sp := make([]byte, 32)
	binary.LittleEndian.PutUint32(sp[0:4], sparseMagic)
	binary.LittleEndian.PutUint16(sp[4:6], 1)
	binary.LittleEndian.PutUint16(sp[8:10], 28)
	binary.LittleEndian.PutUint16(sp[10:12], 12)
	binary.LittleEndian.PutUint32(sp[12:16], 4096)
	binary.LittleEndian.PutUint32(sp[16:20], 1024)

	insp, err := InspectFlashImage(writeTempBytes(t, "super.img", sp))
	if err != nil {
		t.Fatalf("InspectFlashImage(sparse): %v", err)
	}
	if !insp.IsSparse || insp.Format != "android_sparse" || insp.UnsparsedSize != 4096*1024 {
		t.Errorf("unexpected sparse inspection: %+v", insp)
	}

	overflow := make([]byte, 32)
	binary.LittleEndian.PutUint32(overflow[0:4], sparseMagic)
	binary.LittleEndian.PutUint16(overflow[4:6], 1)
	binary.LittleEndian.PutUint16(overflow[8:10], 28)
	binary.LittleEndian.PutUint16(overflow[10:12], 12)
	binary.LittleEndian.PutUint32(overflow[12:16], 0xFFFFFFFF)
	binary.LittleEndian.PutUint32(overflow[16:20], 0xFFFFFFFF)

	inspOv, err := InspectFlashImage(writeTempBytes(t, "maxsparse.img", overflow))
	if err != nil {
		t.Fatalf("InspectFlashImage(max sparse): %v", err)
	}
	wantMax := uint64(0xFFFFFFFF) * uint64(0xFFFFFFFF)
	if inspOv.UnsparsedSize != wantMax {
		t.Errorf("expected UnsparsedSize=%d, got %d", wantMax, inspOv.UnsparsedSize)
	}
}

func makeSparseBytes(chunkType uint16, payload []byte) []byte {
	hdr := make([]byte, 28+12+len(payload))
	binary.LittleEndian.PutUint32(hdr[0:4], sparseMagic)
	binary.LittleEndian.PutUint16(hdr[4:6], 1)
	binary.LittleEndian.PutUint16(hdr[8:10], 28)
	binary.LittleEndian.PutUint16(hdr[10:12], 12)
	binary.LittleEndian.PutUint32(hdr[12:16], 4096)
	binary.LittleEndian.PutUint32(hdr[16:20], 1)
	binary.LittleEndian.PutUint32(hdr[20:24], 1)
	binary.LittleEndian.PutUint16(hdr[28:30], chunkType)
	binary.LittleEndian.PutUint32(hdr[32:36], 1)
	binary.LittleEndian.PutUint32(hdr[36:40], uint32(12+len(payload)))
	copy(hdr[40:], payload)
	return hdr
}

func TestInspectFlashImage_SparseInnerHeaders(t *testing.T) {
	sb := writeTempBytes(t, "sparse_boot.img", makeSparseBytes(sparseChunkRaw, makeTestBootImg(4, 1500000, 0)))
	inspBoot, err := InspectFlashImage(sb)
	if err != nil || !inspBoot.IsSparse || inspBoot.InnerFormat != "android_boot" || inspBoot.BootInfo == nil {
		t.Fatalf("expected sparse android_boot inner format, got %+v (err=%v)", inspBoot, err)
	}

	vb := make([]byte, 64)
	copy(vb[0:8], []byte("VNDRBOOT"))
	binary.LittleEndian.PutUint32(vb[8:12], 4)
	svb := writeTempBytes(t, "sparse_vb.img", makeSparseBytes(sparseChunkRaw, vb))
	inspVB, err := InspectFlashImage(svb)
	if err != nil || inspVB.InnerFormat != "vendor_boot" || inspVB.VendorBootVer != 4 {
		t.Fatalf("expected sparse vendor_boot inner format, got %+v (err=%v)", inspVB, err)
	}

	sraw := writeTempBytes(t, "sparse_sys.img", makeSparseBytes(sparseChunkRaw, make([]byte, 512)))
	inspRaw, err := InspectFlashImage(sraw)
	if err != nil || inspRaw.InnerFormat != "raw" {
		t.Fatalf("expected sparse raw inner format, got %+v (err=%v)", inspRaw, err)
	}

	sdont := writeTempBytes(t, "sparse_dc.img", makeSparseBytes(0xCAC3, nil))
	inspDC, err := InspectFlashImage(sdont)
	if err != nil || inspDC.InnerFormat != "unknown" {
		t.Fatalf("expected sparse DONT_CARE inner format=unknown, got %+v (err=%v)", inspDC, err)
	}

	// Regression for 32-bit int32 overflow when raw chunk total_sz > 2 GiB.
	hugeChunk := makeSparseBytes(sparseChunkRaw, makeTestBootImg(4, 1500000, 0))
	binary.LittleEndian.PutUint32(hugeChunk[36:40], 0xFFFFFFFF)
	inspHuge, err := InspectFlashImage(writeTempBytes(t, "sparse_huge_chunk.img", hugeChunk))
	if err != nil || inspHuge.InnerFormat != "android_boot" || inspHuge.BootInfo == nil {
		t.Fatalf("expected huge sparse raw chunk to classify android_boot without panic, got %+v (err=%v)", inspHuge, err)
	}
}

func TestInspectFlashImage_ContainersAndRawErrors(t *testing.T) {
	tarStub := make([]byte, 512)
	copy(tarStub[257:263], []byte("ustar\x00"))

	containers := []struct {
		name   string
		bytes  []byte
		format string
	}{
		{"rom.zip", []byte("PK\x03\x04rest"), "zip"},
		{"payload.bin", []byte("CrAUrest"), "ota_payload"},
		{"boot.img.gz", []byte{0x1f, 0x8b, 0x08, 0x00}, "gzip"},
		{"boot.img.xz", []byte{0xfd, '7', 'z', 'X', 'Z', 0x00, 0x01}, "xz"},
		{"boot.img.zst", []byte{0x28, 0xb5, 0x2f, 0xfd, 0x00}, "zstd"},
		{"boot.img.lz4", []byte{0x04, 0x22, 0x4d, 0x18, 0x00}, "lz4"},
		{"legacy.lz4", []byte{0x02, 0x21, 0x4c, 0x18, 0x00}, "lz4"},
		{"fw.7z", []byte{0x37, 0x7a, 0xbc, 0xaf, 0x27, 0x1c}, "7z"},
		{"boot.bz2", []byte("BZh9rest"), "bzip2"},
		{"AP.tar.md5", tarStub, "tar"},
		{"error.img", []byte("  <!DOCTYPE html><html><body>404</body></html>"), "html"},
	}

	for _, tc := range containers {
		insp, err := InspectFlashImage(writeTempBytes(t, tc.name, tc.bytes))
		if err != nil {
			t.Fatalf("%s failed unexpectedly: %v", tc.name, err)
		}
		if insp.Format != tc.format || insp.ContainerError == "" {
			t.Errorf("%s: got format=%q err=%q, want format=%q + error", tc.name, insp.Format, insp.ContainerError, tc.format)
		}
	}

	smallRaw, err := InspectFlashImage(writeTempBytes(t, "vbmeta.img", make([]byte, 512)))
	if err != nil || smallRaw.Format != "raw" || smallRaw.FileSize != 512 {
		t.Errorf("small raw image failed: insp=%+v err=%v", smallRaw, err)
	}

	emptyPath := writeTempBytes(t, "empty.img", nil)
	if _, err := InspectFlashImage(emptyPath); err == nil {
		t.Errorf("expected error for empty image")
	}
	if _, err := InspectFlashImage(t.TempDir()); err == nil {
		t.Errorf("expected error for directory")
	}
	if _, err := InspectFlashImage(filepath.Join(t.TempDir(), "missing.img")); err == nil {
		t.Errorf("expected error for missing file")
	}
}

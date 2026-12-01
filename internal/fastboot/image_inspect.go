package fastboot

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/A7E28/babe/internal/image"
)

const (
	sparseMagic      uint32 = 0xED26FF3A
	sparseChunkRaw   uint16 = 0xCAC1
	vendorBootMagic         = "VNDRBOOT"
	inspectHeaderLen        = 2048
)

type ImageInspection struct {
	FilePath       string               `json:"file_path"`
	FileSize       int64                `json:"file_size"`
	Format         string               `json:"format"`
	InnerFormat    string               `json:"inner_format,omitempty"`
	IsSparse       bool                 `json:"is_sparse,omitempty"`
	UnsparsedSize  uint64               `json:"unsparsed_size,omitempty"`
	BootInfo       *image.BootImageInfo `json:"boot_info,omitempty"`
	VendorBootVer  uint32               `json:"vendor_boot_version,omitempty"`
	ContainerError string               `json:"-"`
}

func InspectFlashImage(imgPath string) (*ImageInspection, error) {
	fi, err := os.Stat(imgPath)
	if err != nil {
		return nil, fmt.Errorf("stat image file: %w", err)
	}
	if fi.IsDir() || fi.Size() == 0 {
		return nil, fmt.Errorf("invalid or empty image file: %s", imgPath)
	}

	f, err := os.Open(imgPath)
	if err != nil {
		return nil, fmt.Errorf("open image file: %w", err)
	}
	defer f.Close()

	head, err := readHeaderBytes(f, inspectHeaderLen)
	if err != nil {
		return nil, fmt.Errorf("read image header: %w", err)
	}

	insp := &ImageInspection{
		FilePath: imgPath,
		FileSize: fi.Size(),
		Format:   "raw",
	}

	if format, cErr := detectForbiddenContainer(head); cErr != "" {
		insp.Format = format
		insp.ContainerError = cErr
		return insp, nil
	}

	if isSparseHeader(head) {
		inspectSparseImage(f, head, insp)
		return insp, nil
	}

	if format, bootInfo, vbVer := classifyPayloadHeader(head, imgPath, fi.Size()); format != "raw" {
		insp.Format = format
		insp.BootInfo = bootInfo
		insp.VendorBootVer = vbVer
		return insp, nil
	}

	return insp, nil
}

func isSparseHeader(head []byte) bool {
	return len(head) >= 28 &&
		binary.LittleEndian.Uint32(head[0:4]) == sparseMagic &&
		binary.LittleEndian.Uint16(head[4:6]) == 1 &&
		binary.LittleEndian.Uint16(head[8:10]) >= 28 &&
		binary.LittleEndian.Uint16(head[10:12]) >= 12
}

func inspectSparseImage(f io.ReadSeeker, head []byte, insp *ImageInspection) {
	fileHdrSz := binary.LittleEndian.Uint16(head[8:10])
	chunkHdrSz := binary.LittleEndian.Uint16(head[10:12])
	blkSz := uint64(binary.LittleEndian.Uint32(head[12:16]))
	totalBlks := uint64(binary.LittleEndian.Uint32(head[16:20]))
	totalChunks := binary.LittleEndian.Uint32(head[20:24])

	insp.Format = "android_sparse"
	insp.IsSparse = true
	insp.InnerFormat = "unknown"
	if blkSz > 0 && totalBlks <= math.MaxUint64/blkSz {
		insp.UnsparsedSize = blkSz * totalBlks
	}
	if totalChunks == 0 {
		return
	}

	if _, err := f.Seek(int64(fileHdrSz), io.SeekStart); err != nil {
		return
	}
	chunkHdr, err := readHeaderBytes(f, 12)
	if err != nil || len(chunkHdr) < 12 {
		return
	}
	chunkType := binary.LittleEndian.Uint16(chunkHdr[0:2])
	chunkTotalSz := binary.LittleEndian.Uint32(chunkHdr[8:12])
	if chunkType != sparseChunkRaw || chunkTotalSz <= uint32(chunkHdrSz) {
		return
	}

	rawSz := chunkTotalSz - uint32(chunkHdrSz)
	if rawSz > inspectHeaderLen {
		rawSz = inspectHeaderLen
	}
	payloadAvail := int(rawSz)
	if _, err := f.Seek(int64(fileHdrSz)+int64(chunkHdrSz), io.SeekStart); err != nil {
		return
	}
	innerHead, err := readHeaderBytes(f, payloadAvail)
	if err != nil || len(innerHead) == 0 {
		return
	}

	innerFmt, bootInfo, vbVer := classifyPayloadHeader(innerHead, insp.FilePath, insp.FileSize)
	insp.InnerFormat = innerFmt
	insp.BootInfo = bootInfo
	insp.VendorBootVer = vbVer
}

func classifyPayloadHeader(head []byte, imgPath string, fileSize int64) (string, *image.BootImageInfo, uint32) {
	if len(head) >= inspectHeaderLen && string(head[:8]) == image.BootMagic {
		if bootInfo, err := image.ParseBootImageHeader(bytes.NewReader(head)); err == nil {
			bootInfo.FilePath = imgPath
			bootInfo.FileSize = fileSize
			return "android_boot", bootInfo, 0
		}
	}
	if len(head) >= 12 && string(head[:8]) == vendorBootMagic {
		return "vendor_boot", nil, binary.LittleEndian.Uint32(head[8:12])
	}
	return "raw", nil, 0
}

func readHeaderBytes(r io.Reader, limit int) ([]byte, error) {
	buf := make([]byte, limit)
	n := 0
	for n < limit {
		readN, err := r.Read(buf[n:])
		n += readN
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	return buf[:n], nil
}

func detectForbiddenContainer(head []byte) (string, string) {
	switch {
	case len(head) >= 4 && (bytes.Equal(head[:4], []byte("PK\x03\x04")) || bytes.Equal(head[:4], []byte("PK\x05\x06"))):
		return "zip", "file is a ZIP archive, not a raw partition image (extract it first or use fastboot update)"
	case len(head) >= 4 && string(head[:4]) == "CrAU":
		return "ota_payload", "file is an Android OTA payload.bin (CrAU), not a partition image (extract partitions first with 'babe image payload extract')"
	case len(head) >= 2 && head[0] == 0x1f && head[1] == 0x8b:
		return "gzip", "file is GZIP-compressed; decompress it before flashing"
	case len(head) >= 6 && bytes.Equal(head[:6], []byte{0xfd, '7', 'z', 'X', 'Z', 0x00}):
		return "xz", "file is XZ-compressed; decompress it before flashing"
	case len(head) >= 4 && bytes.Equal(head[:4], []byte{0x28, 0xb5, 0x2f, 0xfd}):
		return "zstd", "file is Zstandard-compressed; decompress it before flashing"
	case len(head) >= 4 && (bytes.Equal(head[:4], []byte{0x04, 0x22, 0x4d, 0x18}) || bytes.Equal(head[:4], []byte{0x02, 0x21, 0x4c, 0x18})):
		return "lz4", "file is LZ4-compressed; decompress it before flashing"
	case len(head) >= 6 && bytes.Equal(head[:6], []byte{0x37, 0x7a, 0xbc, 0xaf, 0x27, 0x1c}):
		return "7z", "file is a 7z archive; extract it before flashing"
	case len(head) >= 4 && bytes.Equal(head[:3], []byte("BZh")) && head[3] >= '1' && head[3] <= '9':
		return "bzip2", "file is bzip2-compressed; decompress it before flashing"
	case len(head) >= 263 && string(head[257:262]) == "ustar" && (head[262] == 0 || head[262] == ' ') &&
		!isSparseHeader(head) && string(head[:8]) != image.BootMagic && string(head[:8]) != vendorBootMagic:
		return "tar", "file is a TAR/Odin archive, not a raw partition image (extract it first)"
	}

	sampleLen := len(head)
	if sampleLen > 64 {
		sampleLen = 64
	}
	trimmed := strings.ToLower(strings.TrimSpace(string(head[:sampleLen])))
	if strings.HasPrefix(trimmed, "<!doctype") || strings.HasPrefix(trimmed, "<html") {
		return "html", "file appears to be an HTML document (likely a failed download), not a binary image"
	}
	return "", ""
}

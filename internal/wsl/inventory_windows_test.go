package wsl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInspectDiskReadsUnicodeFileAndActualVolume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "虚拟 试验.vhdx")
	content := []byte("metadata fixture")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	disk, err := inspectDisk(path)
	if err != nil {
		t.Fatal(err)
	}
	if disk.Path != path || disk.LengthBytes != uint64(len(content)) || disk.FreeBytes == 0 ||
		!strings.HasPrefix(disk.VolumeID, `\\?\Volume{`) {
		t.Fatalf("unexpected disk metadata: %+v", disk)
	}
}

func TestDiskPartPathExcludesUnverifiedInput(t *testing.T) {
	if !diskPartDOSPath(`E:\WSL Lab\custom.vhdx`) {
		t.Fatal("plain absolute DOS path should be valid")
	}
	for _, path := range []string{
		`E:relative.vhdx`, `\\server\share\disk.vhdx`, `E:\虚拟.vhdx`,
		"E:\\disk.vhdx\"\ncompact vdisk", "E:\\" + strings.Repeat("x", 260),
	} {
		if diskPartDOSPath(path) {
			t.Errorf("accepted unsafe DiskPart script path: %q", path)
		}
	}
}

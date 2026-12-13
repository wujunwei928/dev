package wsl

import (
	"encoding/binary"
	"reflect"
	"testing"
	"unicode/utf16"
)

func TestWSLInventoryPreservesNames(t *testing.T) {
	text := "  NAME                       STATE           VERSION\r\n" +
		"* 开发  Lab (蓝)              Running         2\r\n" +
		"  distro-with-digits 12      Stopped         1\r\n" +
		"  moving system              Uninstalling    2\r\n"
	expect := []Distribution{
		{Name: "开发  Lab (蓝)", State: "Running", Version: 2},
		{Name: "distro-with-digits 12", State: "Stopped", Version: 1},
		{Name: "moving system", State: "Uninstalling", Version: 2},
	}
	wide := binary.LittleEndian.AppendUint16(nil, 0xfeff)
	for _, value := range utf16.Encode([]rune(text)) {
		wide = binary.LittleEndian.AppendUint16(wide, value)
	}
	for _, data := range [][]byte{[]byte(text), wide, wide[2:]} {
		if got := parseInventory(decodeOutput(data)); !reflect.DeepEqual(got, expect) {
			t.Fatalf("inventory = %+v, want %+v", got, expect)
		}
	}
}

func TestNativeCompactOnlyWhenAdvertised(t *testing.T) {
	tests := map[string]Method{
		"  --manage <Distro>\r\n      --compact\r\n          压缩磁盘\r\n": Native,
		"  --manage <Distro>\n      --move <Location>\n":               DiskPart,
		"  --manage <Distro>\n      --compact-preview\n":               DiskPart,
	}
	for help, want := range tests {
		if got := compactMethod(help); got != want {
			t.Errorf("compactMethod(%q) = %v, want %v", help, got, want)
		}
	}
}

func TestSelectTargetRefusesAmbiguousAndUnavailable(t *testing.T) {
	disk := &Disk{Path: "registered.vhdx", VolumeID: "volume-guid", fileID: 4}
	items := []Distribution{
		{Name: "Lab", Version: 2, Disk: disk},
		{Name: "Lab 2", Version: 2, Disk: disk},
		{Name: "Legacy", Version: 1},
		{Name: "Missing", Version: 2, Issue: "missing VHDX"},
	}
	target, err := selectTarget(items, "lab")
	if err != nil || target.Name != "Lab" {
		t.Fatalf("select exact target: %+v, %v", target, err)
	}
	for _, name := range []string{"La", "legacy", "missing"} {
		if _, err := selectTarget(items, name); err == nil {
			t.Errorf("accepted unavailable target %q", name)
		}
	}
	if _, err := selectTarget(append(items, items[0]), "Lab"); err == nil {
		t.Error("accepted duplicate disk registration")
	}
	replaced := target
	replaced.Disk = &Disk{Path: disk.Path, VolumeID: disk.VolumeID, fileID: disk.fileID + 1}
	if sameTarget(target, replaced) {
		t.Error("accepted a different file at the same path")
	}
}

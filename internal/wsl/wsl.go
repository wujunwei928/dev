package wsl

import (
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"
)

var ErrWindowsOnly = errors.New("WSL 磁盘管理只能在 Windows 宿主机上运行")

type Distribution struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
	State   string `json:"state"`
	Disk    *Disk  `json:"disk,omitempty"`
	Issue   string `json:"issue,omitempty"`
}

type Disk struct {
	Path         string   `json:"path"`
	LengthBytes  uint64   `json:"length_bytes"`
	VolumeID     string   `json:"volume_id"`
	VolumeMounts []string `json:"volume_mounts"`
	FreeBytes    uint64   `json:"free_bytes"`
	fileID       uint64
}

type Method string

const (
	Native   Method = "native"
	DiskPart Method = "diskpart"
)

type Plan struct {
	Target            Distribution `json:"target"`
	Method            Method       `json:"method"`
	RequiresElevation bool         `json:"requires_elevation"`
}

type Result struct {
	Plan         Plan   `json:"plan"`
	Compacted    bool   `json:"compacted"`
	After        *Disk  `json:"after,omitempty"`
	FreedBytes   *int64 `json:"freed_bytes,omitempty"`
	BootVerified bool   `json:"boot_verified"`
	Issue        string `json:"issue,omitempty"`
}

// WSL 在一些版本的重定向输出中使用 UTF-16LE，较新版本可请求 UTF-8。
func decodeOutput(data []byte) string {
	if len(data) >= 2 && (data[1] == 0 || data[0] == 0xff && data[1] == 0xfe) {
		words := make([]uint16, len(data)/2)
		for i := range words {
			words[i] = binary.LittleEndian.Uint16(data[2*i:])
		}
		return strings.TrimPrefix(string(utf16.Decode(words)), "\ufeff")
	}
	return strings.TrimPrefix(string(data), "\ufeff")
}

// WSL 用空格对齐列。状态可能含单个空格，发行版名称可含连续空格。
var inventoryRow = regexp.MustCompile("^[* ] (.+?) {2,}([^ ]+(?: [^ ]+)*) {2,}([12]) *$")

func parseInventory(output string) []Distribution {
	items := make([]Distribution, 0)
	for _, line := range strings.Split(output, "\n") {
		fields := inventoryRow.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
		if fields == nil {
			continue
		}
		items = append(items, Distribution{
			Name: strings.TrimRight(fields[1], " "), State: fields[2], Version: int(fields[3][0] - '0'),
		})
	}
	return items
}

var nativeCompactOption = regexp.MustCompile("(?m)^[\\t ]+--compact(?:[\\t \\r]|$)")

func compactMethod(help string) Method {
	if nativeCompactOption.MatchString(help) {
		return Native
	}
	return DiskPart
}

func selectTarget(items []Distribution, name string) (Distribution, error) {
	match := -1
	for i := range items {
		if strings.EqualFold(items[i].Name, name) {
			if match >= 0 {
				return Distribution{}, fmt.Errorf("发行版 %q 匹配到多个记录", name)
			}
			match = i
		}
	}
	if match < 0 {
		return Distribution{}, fmt.Errorf("找不到发行版 %q", name)
	}
	target := items[match]
	if target.Issue != "" {
		return Distribution{}, fmt.Errorf("%s: %s", target.Name, target.Issue)
	}
	if target.Version != 2 || target.Disk == nil {
		return Distribution{}, fmt.Errorf("%q 没有可压缩的 WSL 2 VHDX", target.Name)
	}
	return target, nil
}

func sameTarget(a, b Distribution) bool {
	return a.Name == b.Name && a.Disk != nil && b.Disk != nil &&
		strings.EqualFold(a.Disk.Path, b.Disk.Path) &&
		strings.EqualFold(a.Disk.VolumeID, b.Disk.VolumeID) && a.Disk.fileID == b.Disk.fileID
}

package wsl

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const registrationKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Lxss`

func runWSL(ctx context.Context, args ...string) (string, error) {
	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	command := exec.CommandContext(ctx, filepath.Join(systemDir, "wsl.exe"), args...)
	command.Env = append(os.Environ(), "WSL_UTF8=1")
	raw, err := command.CombinedOutput()
	output := decodeOutput(raw)
	if err != nil {
		return output, fmt.Errorf("wsl %s: %w: %s", args[0], err, strings.TrimSpace(output))
	}
	return output, nil
}

type registration struct {
	path  string
	issue error
}

func registrations() (map[string][]registration, error) {
	root, err := registry.OpenKey(registry.CURRENT_USER, strings.TrimPrefix(registrationKey, `HKCU\`), registry.READ)
	if errors.Is(err, registry.ErrNotExist) {
		return map[string][]registration{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	keys, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return nil, err
	}

	entries := make(map[string][]registration)
	for _, key := range keys {
		name, entry, err := readRegistration(root, key)
		if err != nil {
			return nil, err
		}
		if name != "" {
			entries[name] = append(entries[name], entry)
		}
	}
	return entries, nil
}

func readRegistration(root registry.Key, key string) (string, registration, error) {
	entry, err := registry.OpenKey(root, key, registry.QUERY_VALUE)
	if err != nil {
		return "", registration{}, err
	}
	defer entry.Close()
	name, _, err := entry.GetStringValue("DistributionName")
	if errors.Is(err, registry.ErrNotExist) {
		return "", registration{}, nil
	}
	if err != nil {
		return "", registration{}, err
	}
	path, err := registeredDiskPath(entry)
	return name, registration{path: path, issue: err}, nil
}

func registeredDiskPath(entry registry.Key) (string, error) {
	base, _, err := entry.GetStringValue("BasePath")
	if err != nil {
		return "", fmt.Errorf("读取 BasePath: %w", err)
	}
	name, _, err := entry.GetStringValue("VhdFileName")
	if errors.Is(err, registry.ErrNotExist) || err == nil && name == "" {
		name = "ext4.vhdx"
	} else if err != nil {
		return "", fmt.Errorf("读取 VhdFileName: %w", err)
	}
	if !filepath.IsAbs(base) || filepath.Base(name) != name || strings.ContainsAny(name, "/\\:") {
		return "", errors.New("注册表中的 VHDX 路径无效")
	}
	if !strings.EqualFold(filepath.Ext(name), ".vhdx") {
		return "", errors.New("注册的虚拟磁盘不是 VHDX")
	}
	return filepath.Join(base, name), nil
}

func List(ctx context.Context) ([]Distribution, error) {
	entries, err := registrations()
	if err != nil {
		return nil, fmt.Errorf("读取 WSL 注册信息: %w", err)
	}
	if len(entries) == 0 {
		return []Distribution{}, nil
	}
	output, err := runWSL(ctx, "--list", "--verbose")
	if err != nil {
		return nil, err
	}
	items := parseInventory(output)
	seen := make(map[string]bool)
	for i := range items {
		item := &items[i]
		seen[item.Name] = true
		switch {
		case item.Version != 2:
			item.Issue = "WSL 1 发行版没有 VHDX"
		case strings.EqualFold(item.Name, "docker-desktop") || strings.EqualFold(item.Name, "docker-desktop-data"):
			item.Issue = "由 Docker Desktop 管理"
		case len(entries[item.Name]) != 1:
			item.Issue = "无法匹配唯一的 WSL 注册项"
		default:
			entry := entries[item.Name][0]
			if entry.issue != nil {
				item.Issue = entry.issue.Error()
				continue
			}
			disk, err := inspectDisk(entry.path)
			if err != nil {
				item.Issue = err.Error()
			} else {
				item.Disk = &disk
			}
		}
	}

	for name := range entries {
		if !seen[name] {
			items = append(items, Distribution{Name: name, Issue: "无法匹配 WSL CLI 枚举结果"})
		}
	}
	slices.SortFunc(items, func(a, b Distribution) int { return strings.Compare(a.Name, b.Name) })
	return items, nil
}

func inspectDisk(path string) (Disk, error) {
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return Disk{}, err
	}
	// 只打开文件元数据，并允许 WSL 持续读写正在使用的 VHDX。
	handle, err := windows.CreateFile(pointer, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return Disk{}, fmt.Errorf("打开 VHDX %q: %w", path, err)
	}
	defer windows.CloseHandle(handle)
	var fileInfo windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &fileInfo); err != nil {
		return Disk{}, err
	}
	if fileInfo.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return Disk{}, fmt.Errorf("%q 不是普通 VHDX 文件", path)
	}
	// VOLUME_NAME_GUID 解析实际卷，即使路径经过目录挂载点、联接或符号链接。
	volumePath, err := finalPath(handle, 1)
	if err != nil {
		return Disk{}, fmt.Errorf("解析 VHDX 的宿主卷: %w", err)
	}
	prefix, _, ok := strings.Cut(volumePath, `}\`)
	if !ok || !strings.HasPrefix(prefix, `\\?\Volume{`) {
		return Disk{}, fmt.Errorf("无法识别 VHDX 宿主卷: %q", volumePath)
	}
	volumeID := prefix + `}\`
	volumeName, err := windows.UTF16PtrFromString(volumeID)
	if err != nil {
		return Disk{}, err
	}
	var freeBytes uint64
	if err := windows.GetDiskFreeSpaceEx(volumeName, &freeBytes, nil, nil); err != nil {
		return Disk{}, fmt.Errorf("读取宿主卷可用空间: %w", err)
	}
	return Disk{
		Path: path, LengthBytes: uint64(fileInfo.FileSizeHigh)<<32 | uint64(fileInfo.FileSizeLow), VolumeID: volumeID,
		VolumeMounts: volumeMounts(volumeName), FreeBytes: freeBytes,
		fileID: uint64(fileInfo.FileIndexHigh)<<32 | uint64(fileInfo.FileIndexLow),
	}, nil
}

func finalPath(handle windows.Handle, flags uint32) (string, error) {
	buf := make([]uint16, 512)
	for {
		n, err := windows.GetFinalPathNameByHandle(handle, &buf[0], uint32(len(buf)), flags)
		if err != nil {
			return "", err
		}
		if n < uint32(len(buf)) {
			return windows.UTF16ToString(buf[:n]), nil
		}
		buf = make([]uint16, n+1)
	}
}

func volumeMounts(volumeName *uint16) []string {
	buf := make([]uint16, 256)
	var needed uint32
	err := windows.GetVolumePathNamesForVolumeName(volumeName, &buf[0], uint32(len(buf)), &needed)
	if errors.Is(err, windows.ERROR_MORE_DATA) && needed > uint32(len(buf)) {
		buf = make([]uint16, needed)
		err = windows.GetVolumePathNamesForVolumeName(volumeName, &buf[0], uint32(len(buf)), &needed)
	}
	mounts := make([]string, 0)
	if err == nil {
		for len(buf) > 0 && buf[0] != 0 {
			end := slices.Index(buf, 0)
			if end < 0 {
				break
			}
			mounts = append(mounts, windows.UTF16ToString(buf[:end]))
			buf = buf[end+1:]
		}
	}
	return mounts
}

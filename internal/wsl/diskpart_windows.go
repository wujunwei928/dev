package wsl

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func diskPartPath(target Distribution) (string, error) {
	path := strings.TrimPrefix(target.Disk.Path, `\\?\`)
	if diskPartDOSPath(path) {
		if disk, err := inspectDisk(path); err == nil && sameDiskFile(disk, *target.Disk) {
			return path, nil
		}
	}
	// 旧版 DiskPart 脚本的字符编码因版本而异。安全时使用同一文件的短路径。
	pointer, err := windows.UTF16PtrFromString(target.Disk.Path)
	if err != nil {
		return "", err
	}
	buf := make([]uint16, 32768)
	n, err := windows.GetShortPathName(pointer, &buf[0], uint32(len(buf)))
	if err == nil && n < uint32(len(buf)) {
		short := strings.TrimPrefix(windows.UTF16ToString(buf[:n]), `\\?\`)
		if diskPartDOSPath(short) {
			if disk, err := inspectDisk(short); err == nil && sameDiskFile(disk, *target.Disk) {
				return short, nil
			}
		}
	}
	return "", errors.New("旧版 DiskPart 无法确认该 VHDX 的兼容 DOS 路径，请在支持原生压缩的 WSL 上重试")
}

func sameDiskFile(a, b Disk) bool {
	return strings.EqualFold(a.VolumeID, b.VolumeID) && a.fileID == b.fileID
}

func diskPartDOSPath(path string) bool {
	volume := filepath.VolumeName(path)
	if !filepath.IsAbs(path) || len(volume) != 2 || volume[1] != ':' || len(path) >= 260 {
		return false
	}
	for _, char := range path {
		if char < ' ' || char > '~' || char == '"' {
			return false
		}
	}
	return true
}

func runDiskPart(path string) error {
	if !diskPartDOSPath(path) {
		return errors.New("拒绝将无法确认的路径传给 DiskPart")
	}
	// wsl --terminate 返回后 vhdmp 仍持有句柄（内核延迟关闭，实测约 60 秒），
	// compact 撞上未释放的句柄会以“参数不正确”失败，先等文件完全释放再交给 DiskPart。
	if err := waitForDiskRelease(path, 120*time.Second); err != nil {
		return err
	}
	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	app := filepath.Join(systemDir, "diskpart.exe")

	content := fmt.Appendf(nil, "select vdisk file=\"%s\"\r\ncompact vdisk\r\nexit\r\n", path)
	file, err := os.CreateTemp("", "dev-wsl-*.txt")
	if err != nil {
		return err
	}
	name := file.Name()
	defer os.Remove(name)
	_, writeErr := file.Write(content)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}

	// UAC 等待期间禁止其他进程修改或删除脚本，并在锁定后重新核对内容。
	script, err := lockDiskPartScript(name, content)
	if err != nil {
		return err
	}
	defer script.Close()

	if windows.GetCurrentProcessToken().IsElevated() {
		output, err := exec.Command(app, "/s", name).CombinedOutput()
		if err != nil {
			return fmt.Errorf("DiskPart 压缩失败: %w: %s", err, strings.TrimSpace(decodeANSI(output)))
		}
		return nil
	}
	return runElevatedDiskPart(filepath.Join(systemDir, "cmd.exe"), app, name)
}

// 独占打开探测 VHDX 是否仍被 WSL 持有，持有期间轮询等待。
func waitForDiskRelease(path string, timeout time.Duration) error {
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(timeout)
	for {
		handle, err := windows.CreateFile(pointer, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if err == nil {
			windows.CloseHandle(handle)
			return nil
		}
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return fmt.Errorf("确认 VHDX 释放状态失败: %w", err)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("VHDX 等待 %s 后仍被占用（内核 vhdmp 延迟关闭通常约 1 分钟）；请稍后重试", timeout)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// DiskPart 控制台输出使用系统 ANSI 代码页（中文 Windows 为 GBK）。
func decodeANSI(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	const mbErrInvalidChars = 8
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("MultiByteToWideChar")
	r1, _, _ := proc.Call(0, mbErrInvalidChars, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0, 0)
	if r1 == 0 {
		return string(data)
	}
	buf := make([]uint16, r1)
	proc.Call(0, mbErrInvalidChars, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf)
}

// 读取 DiskPart 输出日志，去掉进度刷屏后返回供报错使用的尾部。
func diskPartOutputTail(path string, limit int) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	text := progressLine.ReplaceAllString(decodeANSI(data), "")
	text = strings.TrimSpace(text)
	if len(text) > limit {
		text = text[len(text)-limit:]
	}
	return text
}

var progressLine = regexp.MustCompile(`\s*\d+ percent completed`)

func lockDiskPartScript(path string, expected []byte) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(handle), path)
	got, err := io.ReadAll(io.LimitReader(file, int64(len(expected))+1))
	if err != nil || !bytes.Equal(got, expected) {
		file.Close()
		return nil, errors.Join(errors.New("DiskPart 临时脚本校验失败"), err)
	}
	return file, nil
}

// SHELLEXECUTEINFOW。使用 SEE_MASK_NOCLOSEPROCESS 取得提升后进程的退出状态。
type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	window     windows.Handle
	verb       *uint16
	file       *uint16
	parameters *uint16
	directory  *uint16
	show       int32
	instance   windows.Handle
	idList     uintptr
	class      *uint16
	classKey   windows.Handle
	hotKey     uint32
	icon       windows.Handle
	process    windows.Handle
}

var shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

func runElevatedDiskPart(cmdPath, app, script string) error {
	log, err := os.CreateTemp("", "dev-wsl-log-*.txt")
	if err != nil {
		return err
	}
	logPath := log.Name()
	log.Close()
	defer os.Remove(logPath)
	// DiskPart 的输出无法经 ShellExecuteEx 捕获，改由提权的 cmd 重定向到日志；
	// /c 的外层引号形式保证内层引号路径与重定向被 cmd 正确解析。
	parameters := fmt.Sprintf(`/c ""%s" /s "%s" > "%s" 2>&1"`, app, script, logPath)
	info := shellExecuteInfo{
		mask: 0x40 | 0x100, // SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC
		verb: windows.StringToUTF16Ptr("runas"), file: windows.StringToUTF16Ptr(cmdPath), parameters: windows.StringToUTF16Ptr(parameters),
		show: windows.SW_HIDE,
	}
	info.size = uint32(unsafe.Sizeof(info))
	if err := shellExecuteEx.Find(); err != nil {
		return err
	}
	ok, _, launchErr := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(&info)
	if ok == 0 {
		if errors.Is(launchErr, windows.ERROR_CANCELLED) {
			return errors.New("Windows 管理员授权已取消，DiskPart 未启动")
		}
		return fmt.Errorf("无法以管理员权限启动 DiskPart: %w", launchErr)
	}
	if info.process == 0 {
		return errors.New("DiskPart 已启动，但 Windows 没有返回可等待的进程句柄")
	}
	defer windows.CloseHandle(info.process)
	status, err := windows.WaitForSingleObject(info.process, windows.INFINITE)
	if err != nil {
		return err
	}
	if status != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("等待 DiskPart 失败: %d", status)
	}
	var exitCode uint32
	if err := windows.GetExitCodeProcess(info.process, &exitCode); err != nil {
		return err
	}
	if exitCode != 0 {
		if tail := diskPartOutputTail(logPath, 1500); tail != "" {
			return fmt.Errorf("DiskPart 压缩失败，退出码 %#x (%d):\n%s", exitCode, exitCode, tail)
		}
		return fmt.Errorf("DiskPart 压缩失败，退出码 %#x (%d)，且未能读取 DiskPart 输出日志", exitCode, exitCode)
	}
	return nil
}

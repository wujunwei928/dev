package wsl

import (
	"os"
	"runtime"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWaitForDiskRelease(t *testing.T) {
	file, err := os.CreateTemp("", "dev-wsl-release-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	name := file.Name()
	file.Close()
	defer os.Remove(name)

	if err := waitForDiskRelease(name, 2*time.Second); err != nil {
		t.Fatalf("空闲文件应立即通过探测: %v", err)
	}

	pointer, err := windows.UTF16PtrFromString(name)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(pointer, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)

	if err := waitForDiskRelease(name, 2*time.Second); err == nil {
		t.Fatal("文件被独占持有时应报占用")
	}
}

func TestDecodeANSI(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("依赖系统 ANSI 代码页")
	}
	// GBK 编码的“参数不正确”，中文 Windows（ACP=936）下 DiskPart 的典型报错。
	gbk := []byte{0xB2, 0xCE, 0xCA, 0xFD, 0xB2, 0xBB, 0xD5, 0xFD, 0xC8, 0xB7}
	if got := decodeANSI(gbk); got != "参数不正确" {
		t.Fatalf("GBK 解码结果: %q", got)
	}
}

func TestDiskPartOutputTail(t *testing.T) {
	file, err := os.CreateTemp("", "dev-wsl-tail-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	name := file.Name()
	file.Close()
	defer os.Remove(name)

	// ANSI 输出 + 进度刷屏，尾部应保留结论行且不含进度。
	content := "  10 percent completed\r\n   99 percent completed\r\n\r\nDiskPart 遇到错误: 参数不正确。\r\n"
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	tail := diskPartOutputTail(name, 1500)
	if tail == "" || len(tail) != len("DiskPart 遇到错误: 参数不正确。") {
		t.Fatalf("尾部内容不符合预期: %q", tail)
	}
}

package wsl

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"golang.org/x/sys/windows"
)

func BuildPlan(ctx context.Context, name string) (Plan, error) {
	target, err := currentTarget(ctx, name)
	if err != nil {
		return Plan{}, err
	}
	if target.State != "Running" && target.State != "Stopped" {
		return Plan{}, fmt.Errorf("发行版 %q 当前状态为 %q，请等待其进入稳定状态", target.Name, target.State)
	}
	help, err := runWSL(ctx, "--help")
	// 部分版本打印正常帮助文本后仍返回非零退出码。
	if err != nil && !(strings.Contains(help, "--list") && strings.Contains(help, "--shutdown")) {
		return Plan{}, err
	}
	method := compactMethod(help)
	plan := Plan{Target: target, Method: method}
	if method == DiskPart {
		if _, err := diskPartPath(target); err != nil {
			return Plan{}, err
		}
		plan.RequiresElevation = !windows.GetCurrentProcessToken().IsElevated()
	}
	return plan, nil
}

func currentTarget(ctx context.Context, name string) (Distribution, error) {
	items, err := List(ctx)
	if err != nil {
		return Distribution{}, err
	}
	return selectTarget(items, name)
}

func Compact(ctx context.Context, requested Plan) (result Result, err error) {
	result.Plan = requested
	defer func() {
		if err != nil {
			result.Issue = err.Error()
		}
	}()

	if requested.Target.Disk == nil {
		return result, errors.New("缺少已确认的虚拟磁盘")
	}
	unlock, err := lockTarget(*requested.Target.Disk)
	if err != nil {
		return result, err
	}
	defer unlock()

	plan, err := BuildPlan(ctx, requested.Target.Name)
	if err != nil {
		return result, err
	}
	if !sameTarget(requested.Target, plan.Target) ||
		requested.Target.State != plan.Target.State || requested.Method != plan.Method {
		return result, errors.New("发行版状态、磁盘或压缩方式已改变，请重新查看计划")
	}
	result.Plan = plan
	name := plan.Target.Name
	if plan.Method == Native {
		if _, err := runWSL(ctx, "--manage", name, "--compact"); err != nil {
			return result, err
		}
	} else if err := compactWithDiskPart(ctx, plan.Target); err != nil {
		return result, err
	}
	result.Compacted = true

	after, err := currentTarget(ctx, name)
	if err != nil {
		return result, fmt.Errorf("压缩后读取目标: %w", err)
	}
	if !sameTarget(plan.Target, after) {
		return result, errors.New("压缩后目标虚拟磁盘或宿主卷已改变，无法核对实际回收空间")
	}
	result.After = after.Disk
	freed := int64(after.Disk.FreeBytes) - int64(plan.Target.Disk.FreeBytes)
	result.FreedBytes = &freed

	if _, err := runWSL(ctx, "-d", name, "--cd", "/", "--", "df", "-h", "/"); err != nil {
		return result, fmt.Errorf("已压缩，但 WSL 根文件系统验证失败: %w", err)
	}
	result.BootVerified = true
	if plan.Target.State == "Stopped" && after.State == "Stopped" {
		if _, err := runWSL(ctx, "--terminate", name); err != nil {
			return result, fmt.Errorf("启动验证成功，但未能恢复发行版的停止状态: %w", err)
		}
	}
	return result, nil
}

func compactWithDiskPart(ctx context.Context, before Distribution) error {
	name := before.Name
	if _, err := runWSL(ctx, "-d", name, "-u", "root", "--cd", "/", "--", "fstrim", "-v", "/"); err != nil {
		if before.State == "Stopped" {
			_, stopErr := runWSL(context.WithoutCancel(ctx), "--terminate", name)
			return errors.Join(err, stopErr)
		}
		return err
	}

	if _, err := runWSL(ctx, "--terminate", name); err != nil {
		return err
	}
	stopped, err := currentTarget(ctx, name)
	if err != nil {
		return err
	}
	if stopped.State != "Stopped" || !sameTarget(before, stopped) {
		return errors.New("目标未停止或 VHDX 已改变，已停止 DiskPart 压缩")
	}
	path, err := diskPartPath(stopped)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return runDiskPart(path)
}

// Windows 互斥量由线程持有，压缩及复查期间保持线程和锁绑定。
func lockTarget(disk Disk) (func(), error) {
	key := sha256.Sum256(fmt.Appendf(nil, "%s:%d", strings.ToLower(disk.VolumeID), disk.fileID))
	name, err := windows.UTF16PtrFromString(fmt.Sprintf("Local\\dev-wsl-%x", key))
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateMutexEx(nil, name, 0, windows.SYNCHRONIZE|windows.MUTEX_MODIFY_STATE)
	if err != nil {
		return nil, err
	}
	runtime.LockOSThread()
	status, err := windows.WaitForSingleObject(handle, 0)
	if err != nil || status != windows.WAIT_OBJECT_0 && status != windows.WAIT_ABANDONED {
		runtime.UnlockOSThread()
		windows.CloseHandle(handle)
		if err != nil {
			return nil, err
		}
		return nil, errors.New("该 VHDX 已有压缩任务正在执行")
	}
	return func() {
		windows.ReleaseMutex(handle)
		windows.CloseHandle(handle)
		runtime.UnlockOSThread()
	}, nil
}

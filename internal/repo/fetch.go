package repo

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// fetchTimeout 是单仓库 git fetch 的超时，防止单个慢远程阻塞整体扫描。
const fetchTimeout = 30 * time.Second

// FetchRoot 对 root 直接子级中的每个 git 仓库执行 git fetch --all --prune（联网判定），
// 返回 fetch 失败仓库的绝对路径集合（调用方据此打 ⚠ 远程未验证 标记）。
// fetch 只更新远程跟踪引用，是本工具唯一的写操作；必须在 Scan 之前调用，
// 这样本地判定读到的才是刷新后的缓存。默认模式（本地判定）不调用本函数，零网络。
func FetchRoot(root string) map[string]bool {
	failed := map[string]bool{}

	entries, err := os.ReadDir(root)
	if err != nil {
		return failed // 目录不可读时随后的 Scan 会报错，这里不重复处理
	}

	var dirs []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		if isGitDir(dir) {
			dirs = append(dirs, dir)
		}
	}

	results := make([]bool, len(dirs))
	sem := make(chan struct{}, scanWorkers)
	var wg sync.WaitGroup
	for i, dir := range dirs {
		wg.Add(1)
		go func(i int, dir string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = fetchOne(context.Background(), dir) != nil
		}(i, dir)
	}
	wg.Wait()

	for i, dir := range dirs {
		if results[i] {
			failed[dir] = true
		}
	}
	return failed
}

// fetchOne 在单仓库上执行 git fetch --all --prune。ctx 到期（超时）即中止进程；
// 失败只返回错误，由调用方降级为 ⚠ 远程未验证 标记，不中断其他仓库。
func fetchOne(ctx context.Context, dir string) error {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	out, err := exec.CommandContext(ctx, "git", "-C", dir, "fetch", "--all", "--prune").CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("git fetch 超时（%s）: %w", fetchTimeout, ctx.Err())
		}
		return fmt.Errorf("git fetch: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

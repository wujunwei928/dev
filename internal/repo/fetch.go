package repo

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// fetchTimeout 是单仓库 git fetch 的超时，防止单个慢远程阻塞整体扫描。
const fetchTimeout = 30 * time.Second

// FetchRoot 对 root 下至多 depth 层发现的每个 git 仓库（含容器子仓库）执行
// git fetch --all --prune（联网判定），返回 fetch 失败仓库的绝对路径集合
// （调用方据此打 ⚠ 远程未验证 标记）。
// fetch 只更新远程跟踪引用，是本工具唯一的写操作；必须在 Scan 之前调用，
// 这样本地判定读到的才是刷新后的缓存（发现逻辑与 Scan 共用，见到同一批仓库）。
// 默认模式（本地判定）不调用本函数，零网络。
func FetchRoot(root string, depth int) map[string]bool {
	failed := map[string]bool{}

	top, plans, _, _, _, err := discoverAll(root, depth)
	if err != nil {
		return failed // 目录不可读时随后的 Scan 会报错，这里不重复处理
	}
	var dirs []string
	for _, fr := range top {
		dirs = append(dirs, fr.dir)
	}
	for _, p := range plans {
		for _, fr := range p.repos {
			dirs = append(dirs, fr.dir)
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

// MarkFetchFailed 把 FetchRoot 返回的失败路径集合标记到对应快照上
// （顶层仓库与容器子仓库都覆盖）；nil/空集合为空操作。归类不受影响。
func (res *ScanResult) MarkFetchFailed(failed map[string]bool) {
	if len(failed) == 0 {
		return
	}
	mark := func(s *Snapshot) {
		if failed[s.Path] {
			s.FetchFailed = true
		}
	}
	for i := range res.Repos {
		mark(&res.Repos[i])
	}
	for i := range res.Containers {
		for j := range res.Containers[i].Repos {
			mark(&res.Containers[i].Repos[j])
		}
	}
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

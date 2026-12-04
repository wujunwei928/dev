package repo

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// fetchTimeout 是单仓库 git fetch 的超时，防止单个慢远程阻塞整体扫描。
const fetchTimeout = 30 * time.Second

// fetchAll 对一次发现到的全部仓库（顶层 + 容器子仓库）并发执行
// git fetch --all --prune（联网判定），失败记在该发现项上（foundRepo.fetchFailed），
// 由 collectAll 带进快照成为 ⚠ 远程未验证 标记。
// 必须在 scan 之前调用，本地判定读到的才是刷新后的缓存；与采集共用同一份 discovery，
// fetch 与统计看到同一批仓库。fetch 只更新远程跟踪引用，是本工具唯一的写操作；
// 默认模式（本地判定）不调用本方法，零网络。
func (d *discovery) fetchAll() {
	var jobs []func()
	queue := func(repos []foundRepo) {
		for i := range repos {
			jobs = append(jobs, func() {
				if fetchOne(context.Background(), repos[i].dir) != nil {
					repos[i].fetchFailed = true
				}
			})
		}
	}
	queue(d.top)
	for _, p := range d.plans {
		queue(p.repos)
	}
	parallel(scanWorkers, jobs)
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

package repo

import (
	"context"
	"testing"
)

// 超时机制：ctx 到期时 exec.CommandContext 中止 git fetch，fetchOne 返回错误而非挂起。
// 集成测试无法等待真实的 30s deadline，这里用立即取消的 ctx 模拟——
// deadline 到期时 context 同样转为取消态，走同一条中止路径。
func TestFetchOneContextDeadline(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := fetchOne(ctx, t.TempDir()); err == nil {
		t.Fatal("ctx 已取消时 fetchOne 应返回错误（超时中止生效）")
	}
}

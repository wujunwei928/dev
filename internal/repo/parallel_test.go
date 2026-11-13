package repo

import (
	"sync"
	"sync/atomic"
	"testing"
)

// 接缝 B（共享 worker 池）：全部 job 执行且只执行一次；空 job 列表安全返回。
func TestParallelRunsAllJobs(t *testing.T) {
	parallel(4, nil) // 空 job 列表直接返回
	parallel(4, []func(){})

	var done atomic.Int32
	jobs := make([]func(), 64)
	for i := range jobs {
		jobs[i] = func() { done.Add(1) }
	}
	parallel(4, jobs)
	if got := done.Load(); got != 64 {
		t.Fatalf("parallel 执行 job 数 = %d, want 64", got)
	}
}

// 接缝 B（共享 worker 池）：并发度上限——任意时刻在跑的 job 不超过 workers
// （信号量保证，只断言上界，无时序依赖）。
func TestParallelBoundedConcurrency(t *testing.T) {
	var mu sync.Mutex
	var inflight, peak int
	jobs := make([]func(), 32)
	for i := range jobs {
		jobs[i] = func() {
			mu.Lock()
			inflight++
			if inflight > peak {
				peak = inflight
			}
			mu.Unlock()
			mu.Lock()
			inflight--
			mu.Unlock()
		}
	}
	parallel(2, jobs)
	if peak > 2 {
		t.Fatalf("并发峰值 = %d, want <= 2（worker 池限流）", peak)
	}
}

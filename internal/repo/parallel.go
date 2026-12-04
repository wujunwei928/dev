package repo

import "sync"

// parallel 用 worker 池并发执行 jobs：同一时刻至多 workers 个 job 在运行，
// 全部完成后返回；jobs 为空直接返回。仓库采集（collectAll）、fetch（discovery.fetchAll）
// 与大小测量（runSizeJobs）三处并发共用本帮手，替代各自为政的信号量样板。
func parallel(workers int, jobs []func()) {
	if len(jobs) == 0 {
		return
	}
	if workers < 1 {
		workers = 1
	}
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func(j func()) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			j()
		}(j)
	}
	wg.Wait()
}

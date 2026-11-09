package repo

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// sizeWorkers 是大小计算的并发度（独立 walker 池，与 git 采集池互不影响）。
const sizeWorkers = 8

// sizeJob 是一次目录测量：测得字节数后交给 apply 写回。
type sizeJob struct {
	path string
	apply func(int64)
}

// MeasureSizes 并发测量全部统计单元的目录大小并写回快照：
// 顶层仓库与容器子仓库写入各自的 SizeBytes（整个目录含 .git，即删除后真实释放空间）；
// 容器目录整体测量写入 Container.SizeBytes；
// 顶层条目（仓库+容器+bare+非 git 目录）合计写入 topLevelBytes——
// 每个顶层条目只算一次，容器内子仓库不重复累计（防容器双计）。
// 尽力而为：不可读条目按 0 跳过，不报错。
func (res *ScanResult) MeasureSizes(root string) {
	var topLevel atomic.Int64
	jobs := make([]sizeJob, 0)

	// 顶层条目：仓库 / 容器（整体）/ bare / 非 git 目录。
	for i := range res.Repos {
		i := i
		path := res.Repos[i].Path
		jobs = append(jobs,
			sizeJob{path: path, apply: func(n int64) { res.Repos[i].SizeBytes = n }},
			sizeJob{path: path, apply: func(n int64) { topLevel.Add(n) }},
		)
	}
	for i := range res.Containers {
		i := i
		path := filepath.Join(root, res.Containers[i].Name)
		jobs = append(jobs,
			sizeJob{path: path, apply: func(n int64) { res.Containers[i].SizeBytes = n }},
			sizeJob{path: path, apply: func(n int64) { topLevel.Add(n) }},
		)
		// 容器子仓库单独测量供分组行与已同步可释放口径使用；不计入顶层合计。
		for j := range res.Containers[i].Repos {
			i, j := i, j
			path := res.Containers[i].Repos[j].Path
			jobs = append(jobs, sizeJob{path: path, apply: func(n int64) {
				res.Containers[i].Repos[j].SizeBytes = n
			}})
		}
	}
	for _, name := range res.bareDirs {
		jobs = append(jobs, sizeJob{path: filepath.Join(root, name), apply: func(n int64) { topLevel.Add(n) }})
	}
	for _, name := range res.NonGit {
		jobs = append(jobs, sizeJob{path: filepath.Join(root, name), apply: func(n int64) { topLevel.Add(n) }})
	}

	runSizeJobs(jobs)
	res.topLevelBytes = topLevel.Load()
}

// runSizeJobs 用独立 worker 池并发执行目录测量。
func runSizeJobs(jobs []sizeJob) {
	sem := make(chan struct{}, sizeWorkers)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func(j sizeJob) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			j.apply(dirSize(j.path))
		}(j)
	}
	wg.Wait()
}

// dirSize 尽力而为地累加 dir 下全部普通文件的表观字节数
// （目录项与符号链接不计；硬链接可能重复累计，与 du --apparent-size 同口径）。
func dirSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // 不可读条目/子树跳过，统计其余部分
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// HumanBytes 把字节数格式为人读大小（1024 进制，保留 1 位小数）。
func HumanBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	f := float64(n)
	for _, unit := range []string{"KB", "MB", "GB", "TB", "PB"} {
		f /= 1024
		if f < 1024 {
			return fmt.Sprintf("%.1f %s", f, unit)
		}
	}
	return fmt.Sprintf("%.1f EB", f/1024)
}

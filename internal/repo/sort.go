package repo

import (
	"fmt"
	"sort"
)

// SortKey 是 --sort 的排序键；SortDefault 表示各组用自己的默认键。
type SortKey int

const (
	SortDefault  SortKey = iota // 各组默认：见 defaultLess
	SortSize                    // 统一按大小降序
	SortTime                    // 统一按最后活动降序（新→旧）
	SortCommits                 // 统一按提交数降序
)

// ParseSortKey 解析 --sort 取值；空串为各组默认，非法取值报错。
func ParseSortKey(s string) (SortKey, error) {
	switch s {
	case "", "default":
		return SortDefault, nil
	case "size":
		return SortSize, nil
	case "time":
		return SortTime, nil
	case "commits":
		return SortCommits, nil
	default:
		return SortDefault, fmt.Errorf("未知排序键 %q（可选 size|time|commits）", s)
	}
}

// String 返回 JSON 与人读输出使用的稳定标识。
func (k SortKey) String() string {
	switch k {
	case SortSize:
		return "size"
	case SortTime:
		return "time"
	case SortCommits:
		return "commits"
	default:
		return "default"
	}
}

// sortGroupRepos 原地排序分组内的仓库快照。
// SortDefault 时各组用默认键：已同步按大小、未推送按未推提交数、
// 未提交变更按脏文件数、无远程按最后活动（均降序）；
// 其余键统一覆盖所有分组。并列按名字升序，输出恒确定。
func sortGroupRepos(repos []Snapshot, c Category, k SortKey) {
	var less func(a, b Snapshot) bool
	switch k {
	case SortSize:
		less = func(a, b Snapshot) bool { return a.SizeBytes > b.SizeBytes }
	case SortTime:
		less = func(a, b Snapshot) bool { return a.activityTime().After(b.activityTime()) }
	case SortCommits:
		less = func(a, b Snapshot) bool { return a.CommitCount > b.CommitCount }
	default:
		less = defaultLess(c)
	}
	sort.SliceStable(repos, func(i, j int) bool {
		if less(repos[i], repos[j]) {
			return true
		}
		if less(repos[j], repos[i]) {
			return false
		}
		return repos[i].Name < repos[j].Name // 并列按名字升序
	})
}

// defaultLess 返回分组 c 的默认排序比较（降序）。
func defaultLess(c Category) func(a, b Snapshot) bool {
	switch c {
	case CategorySynced:
		return func(a, b Snapshot) bool { return a.SizeBytes > b.SizeBytes }
	case CategoryUnpushed:
		return func(a, b Snapshot) bool { return a.UnpushedCommits() > b.UnpushedCommits() }
	case CategoryDirty:
		return func(a, b Snapshot) bool { return a.DirtyFiles() > b.DirtyFiles() }
	case CategoryNoRemote:
		return func(a, b Snapshot) bool { return a.activityTime().After(b.activityTime()) }
	default:
		return func(a, b Snapshot) bool { return a.Name < b.Name }
	}
}

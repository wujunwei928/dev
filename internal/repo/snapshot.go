// Package repo 实现 dev repo 子命令的仓库状态采集与分类。
// 采集与分类之间的唯一契约是 Snapshot（仓库状态快照）。
package repo

import "time"

// Branch 是单个本地分支的推送状态（本地判定）。
type Branch struct {
	Name        string `json:"name"`
	HasUpstream bool   `json:"hasUpstream"` // upstream 配置存在且 remote-tracking 引用未消失（gone 视为无）
	Ahead       int    `json:"ahead"`       // 领先 upstream 的提交数
	Behind      int    `json:"behind"`      // 落后 upstream 的提交数（远程已接收而本地未拉的提交）
}

// Snapshot 是单个 git 仓库的状态快照，采集与分类的唯一契约。
// 零值字段表示"无/0"；分类只依赖快照，不接触 git。
type Snapshot struct {
	Name      string   `json:"name"` // 仓库名（目标目录下的一级子目录名）
	Path      string   `json:"path"` // 仓库绝对路径
	Branch    string   `json:"branch"`
	HasRemote bool     `json:"hasRemote"` // 是否配置了任何 remote
	Branches  []Branch `json:"branches"`  // 所有本地分支的推送状态（分类与分支明细的判定口径）

	Detached       bool `json:"detached"`       // HEAD 处于 detached 状态（不在任何分支上）
	DetachedPushed bool `json:"detachedPushed"` // detached HEAD 的提交是否可达任一远程跟踪引用（仅 Detached 时有意义）
	ZeroCommits    bool `json:"zeroCommits"`    // 零提交（unborn HEAD），无推送判定
	Stash          int  `json:"stash"`          // stash 条目数（附加标记，非空计入未提交变更）

	Staged    int `json:"staged"`
	Modified  int `json:"modified"`
	Untracked int `json:"untracked"`

	// 以下为当前分支的展示用快照值（由 Branches 派生，供 JSON 消费方免于自取）；
	// 分类判定一律用上面的全分支口径字段，不读这两个。
	HasUpstream bool `json:"hasUpstream"` // 当前分支是否有 upstream
	Ahead       int  `json:"ahead"`       // 当前分支领先 upstream 的提交数
	Behind      int  `json:"behind"`      // 落后数合计：各有 upstream 分支的 behind 之和（行内附加标记，不影响归类）

	CommitCount  int    `json:"commitCount"`  // HEAD 可达提交总数（活跃度参考）
	LastActivity string `json:"lastActivity"` // 最后活动时间（HEAD 的 committer 时间，RFC3339；零提交为空串）
	SizeBytes    int64  `json:"sizeBytes"`    // 整个仓库目录（含 .git）的字节数，即删除后真实释放空间

	FetchFailed bool `json:"fetchFailed"` // --fetch 模式下 fetch 失败（⚠ 远程未验证）；不影响归类，默认模式恒为 false
}

// activityTime 返回 LastActivity 解析后的时间；空串或无法解析返回零值（排序恒排最后）。
func (s Snapshot) activityTime() time.Time {
	if s.LastActivity == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, s.LastActivity)
	if err != nil {
		return time.Time{}
	}
	return t
}

// UnpushedCommits 返回全分支未推提交合计：各本地分支 ahead 之和；
// detached HEAD 的提交不可达任何远程时，HEAD 提交本身按 1 个计。
func (s Snapshot) UnpushedCommits() int {
	n := 0
	for _, b := range s.Branches {
		n += b.Ahead
	}
	if s.Detached && !s.DetachedPushed {
		n++
	}
	return n
}

// DirtyFiles 返回脏文件数：staged+modified+untracked（不含 stash 条目）。
func (s Snapshot) DirtyFiles() int {
	return s.Staged + s.Modified + s.Untracked
}

// Category 是互斥四类归档，严重度从高到低排列（无远程 > 未推送 > 未提交变更 > 已同步）。
type Category int

const (
	CategoryNoRemote Category = iota + 1 // 无远程
	CategoryUnpushed                     // 未推送
	CategoryDirty                        // 未提交变更
	CategorySynced                       // 已同步
)

// key 是 JSON 输出与脚本消费用的稳定英文标识。
func (c Category) key() string {
	switch c {
	case CategoryNoRemote:
		return "no-remote"
	case CategoryUnpushed:
		return "unpushed"
	case CategoryDirty:
		return "dirty"
	case CategorySynced:
		return "synced"
	default:
		return "unknown"
	}
}

// String 返回 GLOSSARY.md 定义的中文术语。
func (c Category) String() string {
	switch c {
	case CategoryNoRemote:
		return "无远程"
	case CategoryUnpushed:
		return "未推送"
	case CategoryDirty:
		return "未提交变更"
	case CategorySynced:
		return "已同步"
	default:
		return "未知"
	}
}

// Classify 按严重度互斥归档：无远程 > 未推送 > 未提交变更 > 已同步。
// 推送口径覆盖所有本地分支：任一分支领先 upstream 或无 upstream 即未推送；
// detached HEAD 的提交不可达任何远程跟踪引用亦未推送。
// 零提交仓库无推送判定，按工作区状态归类。
// dirty 口径 = staged/modified/untracked/stash 任一非空（stash-only 归未提交变更）。
func Classify(s Snapshot) Category {
	if !s.HasRemote {
		return CategoryNoRemote
	}
	if s.Detached && !s.DetachedPushed {
		return CategoryUnpushed
	}
	for _, b := range s.Branches {
		if !b.HasUpstream || b.Ahead > 0 {
			return CategoryUnpushed
		}
	}
	if s.Staged > 0 || s.Modified > 0 || s.Untracked > 0 || s.Stash > 0 {
		return CategoryDirty
	}
	return CategorySynced
}

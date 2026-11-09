// Package repo 实现 dev repo 子命令的仓库状态采集与分类。
// 采集与分类之间的唯一契约是 Snapshot（仓库状态快照）。
package repo

// Snapshot 是单个 git 仓库的状态快照，采集与分类的唯一契约。
// 零值字段表示"无/0"；分类只依赖快照，不接触 git。
type Snapshot struct {
	Name        string `json:"name"` // 仓库名（目标目录下的一级子目录名）
	Path        string `json:"path"` // 仓库绝对路径
	Branch      string `json:"branch"`
	HasRemote   bool   `json:"hasRemote"`   // 是否配置了任何 remote
	HasUpstream bool   `json:"hasUpstream"` // 当前分支是否有 upstream
	Ahead       int    `json:"ahead"`       // 当前分支领先 upstream 的提交数
	Staged      int    `json:"staged"`
	Modified    int    `json:"modified"`
	Untracked   int    `json:"untracked"`
	FetchFailed bool   `json:"fetchFailed"` // --fetch 模式下 fetch 失败（⚠ 远程未验证）；不影响归类，默认模式恒为 false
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
// dirty 口径 = staged/modified/untracked 任一非空。
func Classify(s Snapshot) Category {
	if !s.HasRemote {
		return CategoryNoRemote
	}
	if !s.HasUpstream || s.Ahead > 0 {
		return CategoryUnpushed
	}
	if s.Staged > 0 || s.Modified > 0 || s.Untracked > 0 {
		return CategoryDirty
	}
	return CategorySynced
}

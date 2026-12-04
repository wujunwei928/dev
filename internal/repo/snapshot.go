// Package repo 实现 dev repo 子命令的仓库状态统计：对外唯一入口是 Stat（一次统计，
// 返回与 JSON 同构的 Report），调用顺序收在包内。采集与分类之间的唯一契约是
// Snapshot（仓库状态快照）。
package repo

import (
	"strings"
	"time"

	"github.com/pterm/pterm"
)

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
	Name       string   `json:"name"`       // 仓库名（目标目录下的一级子目录名）
	Path       string   `json:"path"`       // 仓库绝对路径
	Branch     string   `json:"branch"`
	IsWorktree bool     `json:"isWorktree"` // linked worktree（git worktree）：与主仓共享对象库的重复检出
	HasRemote  bool     `json:"hasRemote"`  // 是否配置了任何 remote
	Branches   []Branch `json:"branches"`   // 所有本地分支的推送状态（分类与分支明细的判定口径）

	commonDir string // --git-common-dir 的规范化绝对路径（同库去重的键；不出 JSON）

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

	CommitCount  int          `json:"commitCount"`  // HEAD 可达提交总数（活跃度参考）
	LastActivity ActivityTime `json:"lastActivity"` // 最后活动时间（HEAD 的 committer 时间；零提交为零值，JSON 序列化为空串）
	SizeBytes    int64        `json:"sizeBytes"`    // 整个仓库目录（含 .git）的字节数，即删除后真实释放空间

	FetchFailed bool `json:"fetchFailed"` // --fetch 模式下 fetch 失败（⚠ 远程未验证）；不影响归类，默认模式恒为 false

	// CollectErr 非空表示破损仓库（GLOSSARY.md）：发现阶段按 .git 条目认了仓库，
	// 但 git 采集失败（如 .git 是空目录，git 不认）。错误捕获进快照而非上抛，
	// 单个破损仓库不中止整场扫描；破损仓库不进四类分组，由报告层单独汇总。
	CollectErr string `json:"collectErr,omitempty"`
}

// ActivityTime 是最后活动时间的内存表示：存 time.Time，JSON 序列化保持既有
// 字符串契约（RFC3339；零值为空串——零提交仓库无活动，非 time.Time 默认时间戳）。
type ActivityTime time.Time

// MarshalJSON 序列化为 RFC3339 字符串；零值为空串。
func (t ActivityTime) MarshalJSON() ([]byte, error) {
	tt := time.Time(t)
	if tt.IsZero() {
		return []byte(`""`), nil
	}
	return []byte(`"` + tt.Format(time.RFC3339) + `"`), nil
}

// UnmarshalJSON 解析 RFC3339 字符串；空串与 null 为零值（与 MarshalJSON 对称，可无损往返）。
func (t *ActivityTime) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*t = ActivityTime{}
		return nil
	}
	tt, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return err
	}
	*t = ActivityTime(tt)
	return nil
}

// activityTime 返回最后活动时间；零提交仓库为零值（排序恒排最后）。
func (s Snapshot) activityTime() time.Time {
	return time.Time(s.LastActivity)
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

// categoryDesc 是一个类别的完整描述：JSON 标识、中文术语（GLOSSARY.md）、
// 分组节展示样式与分组内默认排序。key()/String()/defaultLess()/分组节样式
// 四处 switch 级联统一收敛到这张表（单一事实来源）。
type categoryDesc struct {
	key   string       // JSON 输出与脚本消费的稳定英文标识
	label string       // GLOSSARY.md 定义的中文术语
	emoji string       // 分组节标题 emoji
	style *pterm.Style // 分组节标题样式
	less  func(a, b Snapshot) bool // 分组内默认排序（降序；并列按名字升序由 sortGroupRepos 处理）
}

// categoryDescs 覆盖全部四个类别；未知类别走各访问器的回退分支。
var categoryDescs = map[Category]categoryDesc{
	CategoryNoRemote: {
		key:   "no-remote",
		label: "无远程",
		emoji: "🚨",
		style: pterm.NewStyle(pterm.Bold, pterm.FgRed),
		less:  func(a, b Snapshot) bool { return a.activityTime().After(b.activityTime()) },
	},
	CategoryUnpushed: {
		key:   "unpushed",
		label: "未推送",
		emoji: "⚠️ ",
		style: pterm.NewStyle(pterm.Bold, pterm.FgYellow),
		less:  func(a, b Snapshot) bool { return a.UnpushedCommits() > b.UnpushedCommits() },
	},
	CategoryDirty: {
		key:   "dirty",
		label: "未提交变更",
		emoji: "📝",
		style: pterm.NewStyle(pterm.Bold, pterm.FgLightBlue),
		less:  func(a, b Snapshot) bool { return a.DirtyFiles() > b.DirtyFiles() },
	},
	CategorySynced: {
		key:   "synced",
		label: "已同步",
		emoji: "✅",
		style: pterm.NewStyle(pterm.Bold, pterm.FgGreen),
		less:  func(a, b Snapshot) bool { return a.SizeBytes > b.SizeBytes },
	},
}

// key 是 JSON 输出与脚本消费用的稳定英文标识（未知类别为 "unknown"）。
func (c Category) key() string {
	if d, ok := categoryDescs[c]; ok {
		return d.key
	}
	return "unknown"
}

// String 返回 GLOSSARY.md 定义的中文术语（未知类别为 "未知"）。
func (c Category) String() string {
	if d, ok := categoryDescs[c]; ok {
		return d.label
	}
	return "未知"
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

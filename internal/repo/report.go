package repo

// Report 是与 pterm 报告同构的机器输出（--json）：分组 + 每仓库快照 + 非 git 目录汇总。
type Report struct {
	Root   string        `json:"root"`
	Groups []Group       `json:"groups"`
	NonGit NonGitSummary `json:"nonGit"`
	Bare   int           `json:"bare"` // bare 仓库跳过计数（不参与分组）
}

// Group 是一个分类节。Groups 数组按固定节序排列，空组也保留（计数 0）。
type Group struct {
	Key   string     `json:"key"` // 稳定英文标识，供脚本消费
	Label string     `json:"label"`
	Count int        `json:"count"`
	Repos []Snapshot `json:"repos"`
}

// NonGitSummary 统计非 git 子目录（bare 仓库不算在内，单独计数见 Report.Bare）。
type NonGitSummary struct {
	Count int      `json:"count"`
	Dirs  []string `json:"dirs"`
}

// groupOrder 是定案的输出节序：✅已同步 → ⚠️未推送 → 📝未提交变更 → 🚨无远程。
var groupOrder = []Category{CategorySynced, CategoryUnpushed, CategoryDirty, CategoryNoRemote}

// BuildReport 对快照做互斥归档并按固定节序组装报告；bare 是跳过计数的 bare 仓库数。
func BuildReport(root string, snapshots []Snapshot, nonGit []string, bare int) Report {
	byCategory := make(map[Category][]Snapshot)
	for _, s := range snapshots {
		c := Classify(s)
		byCategory[c] = append(byCategory[c], s)
	}

	groups := make([]Group, 0, len(groupOrder))
	for _, c := range groupOrder {
		repos := byCategory[c]
		if repos == nil {
			repos = []Snapshot{} // 序列化为 [] 而非 null
		}
		groups = append(groups, Group{
			Key:   c.key(),
			Label: c.String(),
			Count: len(repos),
			Repos: repos,
		})
	}

	if nonGit == nil {
		nonGit = []string{}
	}
	return Report{
		Root:   root,
		Groups: groups,
		NonGit: NonGitSummary{Count: len(nonGit), Dirs: nonGit},
		Bare:   bare,
	}
}

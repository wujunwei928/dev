package repo

// Report 是与 pterm 报告同构的机器输出（--json）：分组 + 容器汇总 + 非 git 目录汇总。
type Report struct {
	Root       string          `json:"root"`
	Groups     []Group         `json:"groups"`
	Containers []ContainerStat `json:"containers"`
	NonGit     NonGitSummary   `json:"nonGit"`
	Bare       int             `json:"bare"` // bare 仓库跳过计数（不参与分组）
}

// Group 是一个分类节。Groups 数组按固定节序排列，空组也保留（计数 0）。
type Group struct {
	Key   string     `json:"key"` // 稳定英文标识，供脚本消费
	Label string     `json:"label"`
	Count int        `json:"count"`
	Repos []Snapshot `json:"repos"`
}

// ContainerStat 是"📦 容器汇总"节的一行：容器目录的子仓库聚合。
// 未推提交与脏文件按全部子仓库合计（与单个子仓库的互斥归类无关）。
type ContainerStat struct {
	Name            string `json:"name"`            // 容器目录名
	Repos           int    `json:"repos"`           // 子仓库数
	NoRemote        int    `json:"noRemote"`        // 无远程子仓库数
	UnpushedCommits int    `json:"unpushedCommits"` // 未推提交合计
	DirtyFiles      int    `json:"dirtyFiles"`      // 脏文件合计（staged+modified+untracked）
}

// NonGitSummary 统计非 git 子目录（bare 仓库不算在内，单独计数见 Report.Bare）。
type NonGitSummary struct {
	Count int      `json:"count"`
	Dirs  []string `json:"dirs"`
}

// groupOrder 是定案的输出节序：✅已同步 → ⚠️未推送 → 📝未提交变更 → 🚨无远程。
var groupOrder = []Category{CategorySynced, CategoryUnpushed, CategoryDirty, CategoryNoRemote}

// BuildReport 对扫描结果做互斥归档并按固定节序组装报告。
// 容器内红牌子仓库以 "容器/仓库" 前缀进对应分类节；
// 已同步子仓库只在容器汇总计数，不逐条列出（GLOSSARY.md 容器目录）。
// bare 是跳过计数的 bare 仓库数（见 ScanResult.Bare）。
func BuildReport(root string, res ScanResult) Report {
	byCategory := make(map[Category][]Snapshot)
	add := func(c Category, s Snapshot) { byCategory[c] = append(byCategory[c], s) }

	for _, s := range res.Repos {
		add(Classify(s), s)
	}

	containers := make([]ContainerStat, 0)
	for _, cont := range res.Containers {
		stat := ContainerStat{Name: cont.Name, Repos: len(cont.Repos)}
		for _, s := range cont.Repos {
			stat.UnpushedCommits += s.Ahead
			stat.DirtyFiles += s.Staged + s.Modified + s.Untracked
			if !s.HasRemote {
				stat.NoRemote++
			}
			if cat := Classify(s); cat != CategorySynced {
				add(cat, s) // 红牌子仓库逐条列出；已同步子仓库仅计数
			}
		}
		containers = append(containers, stat)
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

	nonGit := res.NonGit
	if nonGit == nil {
		nonGit = []string{}
	}
	return Report{
		Root:       root,
		Groups:     groups,
		Containers: containers,
		NonGit:     NonGitSummary{Count: len(nonGit), Dirs: nonGit},
		Bare:       res.Bare,
	}
}

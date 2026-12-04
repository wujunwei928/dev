package repo

import "fmt"

// Report 是与 pterm 报告同构的机器输出（--json）：汇总 + 分组 + 容器汇总 + 非 git 目录汇总。
type Report struct {
	Root       string          `json:"root"`
	Sort       string          `json:"sort"` // 生效的排序键：default|size|time|commits
	Summary    Summary         `json:"summary"`
	Groups     []Group         `json:"groups"`
	Containers []ContainerStat `json:"containers"`
	NonGit     NonGitSummary   `json:"nonGit"`
	Broken     BrokenSummary   `json:"broken"` // 破损仓库汇总（不参与分组，也不计 nonGit/bare）
	Bare       int             `json:"bare"`   // bare 仓库跳过计数（不参与分组）

	// Worktrees 是去重跳过的 linked worktree 显示名（主仓在同场扫描且工作区
	// 干净的重复视图，GLOSSARY.md）；不参与分组与仓库计数，仅提示行与名单。
	Worktrees []string `json:"worktrees"`
	Advice     []string        `json:"advice"` // 💡 确定性建议（纯规则生成）
}

// Summary 是顶部汇总块：仓库总数、总占用与可释放空间（GLOSSARY.md）。
type Summary struct {
	Repos         int   `json:"repos"`         // 仓库总数（一级 + 容器内）
	SubRepos      int   `json:"subRepos"`      // 容器内子仓库数
	Containers    int   `json:"containers"`    // 容器目录数
	NonGitDirs    int   `json:"nonGitDirs"`    // 非 git 顶层目录数
	TotalBytes    int64 `json:"totalBytes"`    // 总占用：顶层条目合计（仓库+容器+bare+非git，容器子仓库不双计）
	FreeableBytes int64 `json:"freeableBytes"` // 可释放空间：已同步仓库合计（GLOSSARY 不限层级，含容器内被抑制的已同步子仓库）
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
	UnpushedCommits int    `json:"unpushedCommits"` // 未推提交合计（全分支口径）
	DirtyFiles      int    `json:"dirtyFiles"`      // 脏文件合计（staged+modified+untracked）
	FetchUnverified int    `json:"fetchUnverified"` // fetch 失败子仓库数（⚠ 远程未验证；含被抑制不逐条列出的已同步子仓库）
	SyncedBytes     int64  `json:"syncedBytes"`     // 已同步子仓库大小合计（并入可释放空间口径）
	SizeBytes       int64  `json:"sizeBytes"`       // 容器整个目录（含全部子仓库）的字节数
}

// NonGitSummary 统计非 git 子目录（bare 仓库不算在内，单独计数见 Report.Bare）。
type NonGitSummary struct {
	Count int      `json:"count"`
	Dirs  []string `json:"dirs"`
}

// BrokenRepo 是破损仓库汇总的一个条目：发现阶段认了仓库但 git 采集失败的目录
// （如 .git 为空目录）。破损是数据不是工具失败，命令仍成功退出。
type BrokenRepo struct {
	Name  string `json:"name"`  // 显示名（容器子仓库带 "容器/" 前缀）
	Path  string `json:"path"`  // 仓库绝对路径
	Error string `json:"error"` // 采集错误信息（如 git remote 失败原因）
}

// BrokenSummary 统计破损仓库（GLOSSARY.md）：不进四类分组、不计 nonGit/bare，
// 单独计数并列出名字（罕见且需人工处理）；其顶层目录大小仍计入总占用，不计入可释放。
type BrokenSummary struct {
	Count int          `json:"count"`
	Repos []BrokenRepo `json:"repos"`
}

// groupOrder 是定案的输出节序：✅已同步 → ⚠️未推送 → 📝未提交变更 → 🚨无远程。
var groupOrder = []Category{CategorySynced, CategoryUnpushed, CategoryDirty, CategoryNoRemote}

// buildReport 对采集结果做互斥归档并按固定节序组装报告，sortKey 决定分组内排序
// （SortDefault 时各组用默认键，见 sortGroupRepos）。
// 容器内红牌子仓库以 "容器/仓库" 前缀进对应分类节；
// 已同步子仓库只在容器汇总计数，不逐条列出（GLOSSARY.md 容器目录），
// 其大小并入可释放空间（GLOSSARY：已同步类仓库合计，不限层级）。
// 破损仓库（CollectErr 非空）不进四类分组也不进容器红牌口径，单独汇总进 Broken。
// bare 是跳过计数的 bare 仓库数（见 scanResult.Bare）。
func buildReport(res scanResult, sortKey SortKey) Report {
	root := res.root
	byCategory := make(map[Category][]Snapshot)
	add := func(c Category, s Snapshot) { byCategory[c] = append(byCategory[c], s) }

	var broken []BrokenRepo
	for _, s := range res.Repos {
		if s.CollectErr != "" {
			broken = append(broken, BrokenRepo{Name: s.Name, Path: s.Path, Error: s.CollectErr})
			continue // 破损 ≠ 无远程：不参与四类归类
		}
		add(Classify(s), s)
	}

	// 可释放空间 = 已同步仓库合计：容器内被抑制的已同步子仓库 + 顶层已同步组（下方分组循环）。
	var freeable int64
	containers := make([]ContainerStat, 0)
	subRepos := 0
	for _, cont := range res.Containers {
		stat := ContainerStat{Name: cont.Name, Repos: len(cont.Repos), SizeBytes: cont.SizeBytes}
		for _, s := range cont.Repos {
			if s.CollectErr != "" {
				broken = append(broken, BrokenRepo{Name: s.Name, Path: s.Path, Error: s.CollectErr})
				continue // 破损子仓库不进容器红牌口径（无远程/未推提交/脏文件），大小照含在容器整体内
			}
			stat.UnpushedCommits += s.UnpushedCommits()
			stat.DirtyFiles += s.DirtyFiles()
			if !s.HasRemote {
				stat.NoRemote++
			}
			if s.FetchFailed {
				stat.FetchUnverified++
			}
			if cat := Classify(s); cat != CategorySynced {
				add(cat, s) // 红牌子仓库逐条列出；已同步子仓库仅计数
			} else {
				stat.SyncedBytes += s.SizeBytes
				freeable += s.SizeBytes
			}
		}
		subRepos += len(cont.Repos)
		containers = append(containers, stat)
	}

	groups := make([]Group, 0, len(groupOrder))
	for _, c := range groupOrder {
		repos := byCategory[c]
		if repos == nil {
			repos = []Snapshot{} // 序列化为 [] 而非 null
		}
		sortGroupRepos(repos, c, sortKey)
		if c == CategorySynced {
			for _, s := range repos {
				freeable += s.SizeBytes
			}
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
	if broken == nil {
		broken = []BrokenRepo{} // 序列化为 [] 而非 null
	}
	worktrees := res.WorktreeSkipped
	if worktrees == nil {
		worktrees = []string{} // 序列化为 [] 而非 null
	}
	return Report{
		Root:       root,
		Sort:       sortKey.String(),
		Summary:    buildSummary(res, subRepos, freeable),
		Groups:     groups,
		Containers: containers,
		NonGit:     NonGitSummary{Count: len(nonGit), Dirs: nonGit},
		Broken:     BrokenSummary{Count: len(broken), Repos: broken},
		Bare:       res.Bare,
		Worktrees:  worktrees,
		Advice:     buildAdvice(groups, containers, freeable),
	}
}

// buildAdvice 生成底部 💡 建议：纯规则、零主观内容，固定按归档严重度排列
// （无远程 > 未推送 > 未提交变更 > 已同步）。容器规则只提示未推提交最多的一个
// （并列取名字序第一个，输出恒确定）。
func buildAdvice(groups []Group, containers []ContainerStat, freeable int64) []string {
	byKey := make(map[string]Group, len(groups))
	for _, g := range groups {
		byKey[g.Key] = g
	}
	advice := []string{}
	if g := byKey["no-remote"]; g.Count > 0 {
		advice = append(advice, fmt.Sprintf("无远程仓库 %d 个，删除后代码无法从远程恢复", g.Count))
	}
	var worst *ContainerStat
	for i := range containers {
		c := &containers[i]
		if c.UnpushedCommits > 0 && (worst == nil || c.UnpushedCommits > worst.UnpushedCommits) {
			worst = c
		}
	}
	if worst != nil {
		advice = append(advice, fmt.Sprintf("容器 %s 有 %d 个未推提交，清理前先处理", worst.Name, worst.UnpushedCommits))
	}
	if g := byKey["dirty"]; g.Count > 0 {
		advice = append(advice, fmt.Sprintf("未提交变更仓库 %d 个，清理前先 commit 或 stash", g.Count))
	}
	if freeable > 0 { // 顶层已同步组或容器内已同步子仓库任一非空即提示（可释放口径不限层级）
		advice = append(advice, fmt.Sprintf("已同步仓库可释放 %s，删除前可先 --fetch 验证远程仍在", HumanBytes(freeable)))
	}
	return advice
}

// buildSummary 组装顶部汇总块。freeable 为已同步组合计大小（buildReport 内算得）。
func buildSummary(res scanResult, subRepos int, freeable int64) Summary {
	return Summary{
		Repos:         len(res.Repos) + subRepos,
		SubRepos:      subRepos,
		Containers:    len(res.Containers),
		NonGitDirs:    len(res.NonGit),
		TotalBytes:    res.topLevelBytes,
		FreeableBytes: freeable,
	}
}

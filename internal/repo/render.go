package repo

import (
	"strconv"
	"strings"
	"time"

	"github.com/pterm/pterm"
)

// section 描述一个分组的展示样式；节序已定案勿改（见报告 Groups 顺序）。
type section struct {
	emoji string
	style *pterm.Style
}

// sections 是分组 key 到展示样式的索引，由类别描述表（categoryDescs）派生，
// 单一事实来源在 snapshot.go。
var sections = func() map[string]section {
	m := make(map[string]section, len(categoryDescs))
	for _, d := range categoryDescs {
		m[d.key] = section{emoji: d.emoji, style: d.style}
	}
	return m
}()

// containerStyle 是"📦 容器汇总"节样式（非分类组，节序固定在 🚨无远程 之后）。
var containerStyle = pterm.NewStyle(pterm.Bold, pterm.FgMagenta)

// adviceStyle 是"💡 建议"节样式（报告最后一节）。
var adviceStyle = pterm.NewStyle(pterm.Bold, pterm.FgCyan)

// brokenStyle 是"⚠ 破损仓库"行样式：与 bare 跳过行同为单行附加信息，
// 黄色提示需人工处理（罕见，名字逐个列出）。
var brokenStyle = pterm.NewStyle(pterm.Bold, pterm.FgYellow)

// detailStyle 是表格下方"分支明细"行样式：灰色弱化，不与表格主体抢注意力。
var detailStyle = pterm.NewStyle(pterm.FgGray)

// RenderReport 以 pterm 分组表格渲染报告
// （✅已同步 → ⚠️未推送 → 📝未提交变更 → 🚨无远程 → 📦容器汇总 → 📌非git目录 → 💡建议，
// bare 仓库与破损仓库仅按跳过/单独计数追加一行，不进分组表格；重复 worktree 视图
// 去重后同样只追加一行跳过名单）。顶部汇总行给出仓库总数、
// 总占用（顶层条目合计）与可释放空间（已同步仓库合计，GLOSSARY.md 不限层级：
// 含容器内不逐条列出的已同步子仓库）。
func RenderReport(r Report) {
	s := r.Summary
	pterm.Info.Printfln("扫描 %s：仓库 %d 个（一级 %d、容器 %d 个内 %d），非 git 目录 %d 个；总占用 %s，可释放 %s（已同步仓库合计）",
		r.Root, s.Repos, s.Repos-s.SubRepos, s.Containers, s.SubRepos, s.NonGitDirs,
		HumanBytes(s.TotalBytes), HumanBytes(s.FreeableBytes))

	for _, g := range r.Groups {
		sec := sections[g.Key]
		pterm.Println()
		pterm.Println(sec.style.Sprint(sec.emoji + g.Label + "（" + strconv.Itoa(g.Count) + "）"))
		if g.Count == 0 {
			continue
		}

		data := pterm.TableData{{"仓库", "分支", "推送", "暂存", "修改", "未跟踪", "stash", "提交", "大小", "活动"}}
		var details []string
		for _, snap := range g.Repos {
			data = append(data, []string{
				repoLabel(snap),
				branchLabel(snap),
				pushSummary(snap),
				strconv.Itoa(snap.Staged),
				strconv.Itoa(snap.Modified),
				strconv.Itoa(snap.Untracked),
				strconv.Itoa(snap.Stash),
				strconv.Itoa(snap.CommitCount),
				HumanBytes(snap.SizeBytes),
				FormatActivity(snap.LastActivity, time.Now()),
			})
			if d := pushDetail(snap); d != "" {
				details = append(details, snap.Name+" ─ "+d)
			}
		}
		if err := pterm.DefaultTable.WithHasHeader().WithData(data).Render(); err != nil {
			pterm.Error.Printfln("渲染分组 %s 失败: %v", g.Label, err)
		}
		// 分支明细：单元格折叠为计数的仓库，表下逐行补全（紧凑摘要+表下明细）。
		if len(details) > 0 {
			pterm.Println(detailStyle.Sprint("分支明细："))
			for _, d := range details {
				pterm.Println(detailStyle.Sprint("  " + d))
			}
		}
	}

	pterm.Println()
	pterm.Println(containerStyle.Sprint("📦容器汇总（" + strconv.Itoa(len(r.Containers)) + "）"))
	if len(r.Containers) > 0 {
		data := pterm.TableData{{"容器", "子仓库", "无远程", "未推提交", "脏文件", "远程未验证", "已同步大小", "大小"}}
		for _, c := range r.Containers {
			data = append(data, []string{
				c.Name,
				strconv.Itoa(c.Repos),
				strconv.Itoa(c.NoRemote),
				strconv.Itoa(c.UnpushedCommits),
				strconv.Itoa(c.DirtyFiles),
				strconv.Itoa(c.FetchUnverified),
				HumanBytes(c.SyncedBytes),
				HumanBytes(c.SizeBytes),
			})
		}
		if err := pterm.DefaultTable.WithHasHeader().WithData(data).Render(); err != nil {
			pterm.Error.Printfln("渲染容器汇总失败: %v", err)
		}
	}

	pterm.Println()
	nonGit := pterm.NewStyle(pterm.Bold, pterm.FgGray).Sprint("📌非git目录（" + strconv.Itoa(r.NonGit.Count) + "）")
	if r.NonGit.Count == 0 {
		pterm.Println(nonGit)
	} else {
		pterm.Println(nonGit + "：" + strings.Join(r.NonGit.Dirs, "、"))
	}
	if r.Broken.Count > 0 { // 与 bare 行同款：仅存在时输出；破损罕见且需人工处理，名字逐个列出
		names := make([]string, 0, len(r.Broken.Repos))
		for _, b := range r.Broken.Repos {
			names = append(names, b.Name)
		}
		pterm.Println(brokenStyle.Sprint("⚠破损仓库（无法读取 git 状态）：" +
			strconv.Itoa(r.Broken.Count) + " 个：" + strings.Join(names, "、")))
	}
	if r.Bare > 0 {
		pterm.Println(pterm.NewStyle(pterm.FgGray).Sprint("bare 仓库（" + strconv.Itoa(r.Bare) + "）已跳过"))
	}
	if len(r.Worktrees) > 0 { // 与 bare 跳过行同款灰字：重复视图已由主仓行表达，此处仅交代去向
		pterm.Println(detailStyle.Sprint("重复 worktree（" + strconv.Itoa(len(r.Worktrees)) +
			"）已跳过（主仓已统计）：" + strings.Join(r.Worktrees, "、")))
	}

	pterm.Println()
	pterm.Println(adviceStyle.Sprint("💡建议（" + strconv.Itoa(len(r.Advice)) + "）"))
	for _, a := range r.Advice {
		pterm.Println("- " + a)
	}
}

// FormatActivity 渲染"活动"列：当年 MM-DD、跨年 YYYY-MM（定案时间格式）、无提交（零值）"-"。
func FormatActivity(t ActivityTime, now time.Time) string {
	at := time.Time(t)
	if at.IsZero() {
		return "-"
	}
	if at.Year() == now.Year() {
		return at.Format("01-02")
	}
	return at.Format("2006-01")
}

// repoLabel 渲染仓库列：保留的 worktree（脏或主仓不在场）追加（worktree）标记，
// --fetch 模式下 fetch 失败的仓库追加 ⚠ 远程未验证 行内标记，
// 提示本地判定未经过远程验证（归类不变，仍按本地数据）。
func repoLabel(snap Snapshot) string {
	label := snap.Name
	if snap.IsWorktree {
		label += "（worktree）"
	}
	if snap.FetchFailed {
		label += " ⚠ 远程未验证"
	}
	return label
}

// pushSummary 渲染"推送"列的紧凑摘要：无问题显示 同步 / 落后远程 N（spec 故事 24
// 的行内附加标记，behind=0 不显示）；单个问题完整展示（main 领先 27）；多个问题
// 折叠为计数（N 分支未推送），完整明细由表下"分支明细"行（pushDetail）补全。
func pushSummary(s Snapshot) string {
	if !s.HasRemote {
		return "-"
	}
	if s.ZeroCommits {
		return "空仓库"
	}
	parts, n, detached := pushParts(s)
	switch {
	case n == 0:
		if s.Behind > 0 {
			return "落后远程 " + strconv.Itoa(s.Behind)
		}
		return "同步"
	case n == 1:
		if s.Behind > 0 {
			return parts[0] + "、落后远程 " + strconv.Itoa(s.Behind)
		}
		return parts[0]
	default:
		unit := "分支"
		if detached {
			unit = "项" // detached HEAD 与分支混合时按"项"计
		}
		return strconv.Itoa(n) + " " + unit + "未推送"
	}
}

// pushDetail 渲染表下"分支明细"行：仅当单元格被折叠为计数（问题数 ≥2）时补全
// 各分支明细与落后标记；单元格已完整表达时返回空串，不重复罗列。
func pushDetail(s Snapshot) string {
	if !s.HasRemote || s.ZeroCommits {
		return ""
	}
	parts, n, _ := pushParts(s)
	if n < 2 {
		return ""
	}
	if s.Behind > 0 {
		parts = append(parts, "落后远程 "+strconv.Itoa(s.Behind))
	}
	return strings.Join(parts, "；")
}

// pushParts 逐项生成推送问题描述并统计问题分支数：detached HEAD 未推送；
// 领先分支"name 领先 N"；无 upstream 分支合并为"…从未推送"
// （≤3 个全列，>3 个列前二 + 总数）。n 按分支计数（合并组按成员数计）。
func pushParts(s Snapshot) (parts []string, n int, detached bool) {
	if s.Detached && !s.DetachedPushed {
		parts = append(parts, "HEAD 未推送")
		n++
		detached = true
	}
	var aheads, nevers []string
	for _, b := range s.Branches {
		switch {
		case !b.HasUpstream:
			nevers = append(nevers, b.Name)
		case b.Ahead > 0:
			aheads = append(aheads, b.Name+" 领先 "+strconv.Itoa(b.Ahead))
		}
	}
	parts = append(parts, aheads...)
	n += len(aheads)
	switch {
	case len(nevers) == 0:
	case len(nevers) <= 3:
		parts = append(parts, strings.Join(nevers, "、")+" 从未推送")
	default:
		parts = append(parts, nevers[0]+"、"+nevers[1]+" 等 "+strconv.Itoa(len(nevers))+" 个分支从未推送")
	}
	n += len(nevers)
	return parts, n, detached
}

// branchLabel 渲染"分支"列：detached HEAD 显示 detached@短哈希。
func branchLabel(s Snapshot) string {
	if s.Detached {
		return "detached@" + s.Branch
	}
	return s.Branch
}

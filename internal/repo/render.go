package repo

import (
	"strconv"
	"strings"

	"github.com/pterm/pterm"
)

// section 描述一个分组的展示样式；节序已定案勿改（见报告 Groups 顺序）。
type section struct {
	emoji string
	style *pterm.Style
}

var sections = map[string]section{
	"synced":    {"✅", pterm.NewStyle(pterm.Bold, pterm.FgGreen)},
	"unpushed":  {"⚠️ ", pterm.NewStyle(pterm.Bold, pterm.FgYellow)},
	"dirty":     {"📝", pterm.NewStyle(pterm.Bold, pterm.FgLightBlue)},
	"no-remote": {"🚨", pterm.NewStyle(pterm.Bold, pterm.FgRed)},
}

// containerStyle 是"📦 容器汇总"节样式（非分类组，节序固定在 🚨无远程 之后）。
var containerStyle = pterm.NewStyle(pterm.Bold, pterm.FgMagenta)

// RenderReport 以 pterm 分组表格渲染报告
// （✅已同步 → ⚠️未推送 → 📝未提交变更 → 🚨无远程 → 📦容器汇总 → 📌非git目录，
// bare 仓库仅按跳过计数追加一行）。
func RenderReport(r Report) {
	listed := 0
	for _, g := range r.Groups {
		listed += g.Count
	}
	// 扫描到的仓库总数 = 分类节条目 + 容器子仓库 - 已在分类节出现的红牌子子仓库。
	// 子仓库的 Name 恒含 "/"（容器/仓库 前缀），顶层目录名不含，据此去重。
	subRepos := 0
	for _, c := range r.Containers {
		subRepos += c.Repos
	}
	redSubs := 0
	for _, g := range r.Groups {
		for _, s := range g.Repos {
			if strings.Contains(s.Name, "/") {
				redSubs++
			}
		}
	}
	pterm.Info.Printfln("扫描 %s：仓库 %d 个（容器 %d 个、子仓库 %d 个），非 git 目录 %d 个",
		r.Root, listed+subRepos-redSubs, len(r.Containers), subRepos, r.NonGit.Count)

	for _, g := range r.Groups {
		s := sections[g.Key]
		pterm.Println()
		pterm.Println(s.style.Sprint(s.emoji + g.Label + "（" + strconv.Itoa(g.Count) + "）"))
		if g.Count == 0 {
			continue
		}

		data := pterm.TableData{{"仓库", "分支", "领先", "暂存", "修改", "未跟踪", "stash"}}
		for _, snap := range g.Repos {
			data = append(data, []string{
				repoLabel(snap),
				branchLabel(snap),
				pushState(snap),
				strconv.Itoa(snap.Staged),
				strconv.Itoa(snap.Modified),
				strconv.Itoa(snap.Untracked),
				strconv.Itoa(snap.Stash),
			})
		}
		if err := pterm.DefaultTable.WithHasHeader().WithData(data).Render(); err != nil {
			pterm.Error.Printfln("渲染分组 %s 失败: %v", g.Label, err)
		}
	}

	pterm.Println()
	pterm.Println(containerStyle.Sprint("📦容器汇总（" + strconv.Itoa(len(r.Containers)) + "）"))
	if len(r.Containers) > 0 {
		data := pterm.TableData{{"容器", "子仓库", "无远程", "未推提交", "脏文件"}}
		for _, c := range r.Containers {
			data = append(data, []string{
				c.Name,
				strconv.Itoa(c.Repos),
				strconv.Itoa(c.NoRemote),
				strconv.Itoa(c.UnpushedCommits),
				strconv.Itoa(c.DirtyFiles),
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
	if r.Bare > 0 {
		pterm.Println(pterm.NewStyle(pterm.FgGray).Sprint("bare 仓库（" + strconv.Itoa(r.Bare) + "）已跳过"))
	}
}

// repoLabel 渲染仓库列：--fetch 模式下 fetch 失败的仓库追加 ⚠ 远程未验证 行内标记，
// 提示本地判定未经过远程验证（归类不变，仍按本地数据）。
func repoLabel(snap Snapshot) string {
	if snap.FetchFailed {
		return snap.Name + " ⚠ 远程未验证"
	}
	return snap.Name
}

// pushState 渲染"领先"列的全分支推送明细：每条未推送分支一个标记（name+N / name无upstream）。
func pushState(s Snapshot) string {
	if !s.HasRemote {
		return "-"
	}
	if s.ZeroCommits {
		return "空仓库"
	}
	var parts []string
	if s.Detached && !s.DetachedPushed {
		parts = append(parts, "HEAD未推送")
	}
	for _, b := range s.Branches {
		switch {
		case !b.HasUpstream:
			parts = append(parts, b.Name+"无upstream")
		case b.Ahead > 0:
			parts = append(parts, b.Name+"+"+strconv.Itoa(b.Ahead))
		}
	}
	if len(parts) == 0 {
		return "0"
	}
	return strings.Join(parts, "、")
}

// branchLabel 渲染"分支"列：detached HEAD 显示 detached@短哈希。
func branchLabel(s Snapshot) string {
	if s.Detached {
		return "detached@" + s.Branch
	}
	return s.Branch
}

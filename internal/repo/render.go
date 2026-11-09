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

// RenderReport 以 pterm 分组表格渲染报告（✅已同步 → ⚠️未推送 → 📝未提交变更 → 🚨无远程 → 📌非git目录）。
func RenderReport(r Report) {
	totalRepos := 0
	for _, g := range r.Groups {
		totalRepos += g.Count
	}
	pterm.Info.Printfln("扫描 %s：仓库 %d 个，非 git 目录 %d 个", r.Root, totalRepos, r.NonGit.Count)

	for _, g := range r.Groups {
		s := sections[g.Key]
		pterm.Println()
		pterm.Println(s.style.Sprint(s.emoji + g.Label + "（" + strconv.Itoa(g.Count) + "）"))
		if g.Count == 0 {
			continue
		}

		data := pterm.TableData{{"仓库", "分支", "领先", "暂存", "修改", "未跟踪"}}
		for _, snap := range g.Repos {
			data = append(data, []string{
				snap.Name,
				snap.Branch,
				pushState(snap),
				strconv.Itoa(snap.Staged),
				strconv.Itoa(snap.Modified),
				strconv.Itoa(snap.Untracked),
			})
		}
		if err := pterm.DefaultTable.WithHasHeader().WithData(data).Render(); err != nil {
			pterm.Error.Printfln("渲染分组 %s 失败: %v", g.Label, err)
		}
	}

	pterm.Println()
	nonGit := pterm.NewStyle(pterm.Bold, pterm.FgGray).Sprint("📌非git目录（" + strconv.Itoa(r.NonGit.Count) + "）")
	if r.NonGit.Count == 0 {
		pterm.Println(nonGit)
		return
	}
	pterm.Println(nonGit + "：" + strings.Join(r.NonGit.Dirs, "、"))
}

// pushState 渲染"领先"列：无远程记 -，未设 upstream 记 无upstream。
func pushState(s Snapshot) string {
	switch {
	case !s.HasRemote:
		return "-"
	case !s.HasUpstream:
		return "无upstream"
	default:
		return strconv.Itoa(s.Ahead)
	}
}

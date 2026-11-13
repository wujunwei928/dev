package cmd

import (
	"encoding/json"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/wujunwei928/dev/internal/repo"
)

func init() {
	rootCmd.AddCommand(NewCmdRepo())
}

// NewCmdRepo 统计目录下 git 仓库状态（磁盘清理前的安全分类）。
func NewCmdRepo() *cobra.Command {
	var jsonOut bool
	var depth int
	var fetch bool
	var sortFlag string

	cmd := &cobra.Command{
		Use:   "repo [路径]",
		Short: "统计目录下 git 仓库状态（磁盘清理前的安全分类）",
		Long: `统计目标目录（默认当前目录）直接子级的 git 仓库状态，
按 无远程 > 未推送 > 未提交变更 > 已同步 互斥归档并分组输出，
每行含 大小（含 .git，即删除后可释放）/ 提交数 / 最后活动。
分组默认排序：已同步按大小、未推送按未推提交数、未提交变更按脏文件数、
无远程按最后活动（降序）；--sort=size|time|commits 统一覆盖。
顶部汇总给出仓库总数、总占用（顶层条目合计）与可释放空间（已同步仓库合计，
不限层级：含容器内不逐条列出的已同步子仓库），
底部给出确定性清理建议。
容器目录（本身非 git、子目录含仓库）自动下钻一层：红牌子子仓库带 容器/ 前缀
逐条列出，已同步子仓库仅在容器汇总计数（--depth 可加深递归）。
破损仓库（.git 存在但 git 无法识别，如空 .git 目录）不进四类分组，
单独计数并列出名字（大小计入总占用，不计入可释放），不中止扫描。
linked worktree（git worktree 检出）与主仓同场扫描且工作区干净时视为重复视图
跳过（分支与推送状态为主仓共享事实，由主仓行表达），单独一行列出跳过名字；
脏 worktree 与主仓不在扫描范围内的 worktree 保留并标记（worktree）。
默认本地判定（离线可用、零网络）；--fetch 先刷新远程缓存再判定，
fetch 失败仅打 ⚠ 远程未验证 标记，不改变归类。只统计不做任何修改
（fetch 仅更新远程跟踪引用）。`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := "."
			if len(args) == 1 {
				target = args[0]
			}
			root, err := filepath.Abs(target)
			if err != nil {
				return err
			}
			sortKey, err := repo.ParseSortKey(sortFlag)
			if err != nil {
				return err
			}

			// 联网判定：必须在 Scan 之前刷新远程跟踪引用，本地判定才能读到新数据。
			// fetch 是本工具唯一的写操作；默认模式跳过本步骤，零网络调用。
			var fetchFailed map[string]bool
			if fetch {
				fetchFailed = repo.FetchRoot(root, depth)
			}

			scan, err := repo.Scan(root, depth)
			if err != nil {
				return err
			}
			scan.MeasureSizes(root)
			// ⚠ 远程未验证 标记要覆盖顶层仓库与容器子仓库（归类不变，仍按本地数据）。
			scan.MarkFetchFailed(fetchFailed)
			report := repo.BuildReport(root, scan, sortKey)

			if jsonOut {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(report)
			}
			repo.RenderReport(report)
			return nil
		},
	}

	cmd.Flags().BoolVar(&jsonOut, "json", false, "以 JSON 输出（与报告同构）")
	cmd.Flags().IntVar(&depth, "depth", repo.DefaultDepth,
		"目录扫描深度（默认 2：容器目录下钻一层；1 为仅扫一级）")
	cmd.Flags().BoolVar(&fetch, "fetch", false, "统计前对每个仓库 git fetch --all --prune 刷新远程缓存（联网判定）")
	cmd.Flags().StringVar(&sortFlag, "sort", "",
		"统一覆盖各组排序：size|time|commits（默认各组按 大小/未推提交/脏文件/最后活动 降序）")
	return cmd
}

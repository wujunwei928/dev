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
	var fetch bool

	cmd := &cobra.Command{
		Use:   "repo [路径]",
		Short: "统计目录下 git 仓库状态（磁盘清理前的安全分类）",
		Long: `统计目标目录（默认当前目录）直接子级的 git 仓库状态，
按 无远程 > 未推送 > 未提交变更 > 已同步 互斥归档并分组输出。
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

			// 联网判定：必须在 Scan 之前刷新远程跟踪引用，本地判定才能读到新数据。
			// fetch 是本工具唯一的写操作；默认模式跳过本步骤，零网络调用。
			var fetchFailed map[string]bool
			if fetch {
				fetchFailed = repo.FetchRoot(root)
			}

			snapshots, nonGit, bare, err := repo.Scan(root)
			if err != nil {
				return err
			}
			for i := range snapshots {
				if fetchFailed[snapshots[i].Path] {
					snapshots[i].FetchFailed = true
				}
			}
			report := repo.BuildReport(root, snapshots, nonGit, bare)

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
	cmd.Flags().BoolVar(&fetch, "fetch", false, "统计前对每个仓库 git fetch --all --prune 刷新远程缓存（联网判定）")
	return cmd
}

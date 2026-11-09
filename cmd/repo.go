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

	cmd := &cobra.Command{
		Use:   "repo [路径]",
		Short: "统计目录下 git 仓库状态（磁盘清理前的安全分类）",
		Long: `统计目标目录（默认当前目录）直接子级的 git 仓库状态，
按 无远程 > 未推送 > 未提交变更 > 已同步 互斥归档并分组输出。
容器目录（本身非 git、子目录含仓库）自动下钻一层：红牌子子仓库带 容器/ 前缀
逐条列出，已同步子仓库仅在容器汇总计数。
默认本地判定（离线可用）。只统计，不做任何修改。`,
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

			scan, err := repo.Scan(root, depth)
			if err != nil {
				return err
			}
			report := repo.BuildReport(root, scan)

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
	return cmd
}

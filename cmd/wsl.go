package cmd

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/mattn/go-runewidth"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/wujunwei928/dev/internal/wsl"
)

func NewCmdWSL() *cobra.Command {
	root := &cobra.Command{
		Use: "wsl", Short: "检查和回收 WSL 2 虚拟磁盘空间（Windows）",
		Args: cobra.NoArgs, SilenceUsage: true,
		// WSL 命令不使用应用配置，只读操作也无需初始化配置文件。
		PersistentPreRun: func(*cobra.Command, []string) {},
		RunE: func(cmd *cobra.Command, _ []string) error {
			input := wslTerminalInput(cmd, false)
			if input == nil {
				return cmd.Help()
			}
			choice, err := wslChoose(input, cmd.ErrOrStderr(), "选择 WSL 操作", []string{
				"列出发行版", "预览压缩计划", "压缩虚拟磁盘",
			})
			if err != nil || choice < 0 {
				return err
			}
			if choice == 0 {
				return wslList(cmd, false)
			}
			return wslAction(cmd, input, "", choice == 2, false, false)
		},
	}

	var listJSON bool
	list := &cobra.Command{
		Use: "list", Short: "只读列出发行版、VHDX 和宿主卷", Args: cobra.NoArgs, SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return wslList(cmd, listJSON)
		},
	}
	list.Flags().BoolVar(&listJSON, "json", false, "输出 JSON")
	root.AddCommand(list, newWSLTargetCommand(false), newWSLTargetCommand(true))
	return root
}

func newWSLTargetCommand(compact bool) *cobra.Command {
	var name string
	var useJSON, yes bool
	cmd := &cobra.Command{
		Use: "plan", Short: "只读预览单个发行版的压缩计划", Args: cobra.NoArgs, SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return wslAction(cmd, wslTerminalInput(cmd, useJSON), name, compact, yes, useJSON)
		},
	}
	if compact {
		cmd.Use = "compact"
		cmd.Short = "压缩单个 WSL 2 发行版的 VHDX"
		cmd.Flags().BoolVar(&yes, "yes", false, "同意关停并压缩由 --distro 指定的发行版")
	}
	cmd.Flags().StringVar(&name, "distro", "", "发行版完整名称，交互终端可省略以打开选择菜单")
	cmd.Flags().BoolVar(&useJSON, "json", false, "输出 JSON，禁用交互提示")
	return cmd
}

func wslTerminalInput(cmd *cobra.Command, useJSON bool) *bufio.Reader {
	input, inputOK := cmd.InOrStdin().(*os.File)
	output, outputOK := cmd.ErrOrStderr().(*os.File)
	if useJSON || !inputOK || !outputOK || !term.IsTerminal(int(input.Fd())) || !term.IsTerminal(int(output.Fd())) {
		return nil
	}
	return bufio.NewReader(input)
}

func wslChoose(input *bufio.Reader, output io.Writer, title string, options []string) (int, error) {
	fmt.Fprintln(output, title)
	for i, option := range options {
		fmt.Fprintf(output, "  %d. %s\n", i+1, option)
	}
	fmt.Fprintln(output, "  0. 取消")
	for {
		fmt.Fprint(output, "请输入编号：")
		line, err := input.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				return -1, nil
			}
			return -1, err
		}
		n, err := strconv.Atoi(strings.TrimSpace(line))
		if err == nil && n >= 0 && n <= len(options) {
			return n - 1, nil
		}
		fmt.Fprintln(output, "请输入列表中的编号。")
	}
}

func wslList(cmd *cobra.Command, useJSON bool) error {
	items, err := wsl.List(cmd.Context())
	if err != nil {
		return err
	}
	if useJSON {
		return json.NewEncoder(cmd.OutOrStdout()).Encode(items)
	}
	if len(items) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "当前 Windows 用户没有已注册的 WSL 发行版。")
		return err
	}
	rows := [][]string{{"发行版", "版本", "状态", "VHDX", "宿主卷可用空间"}}
	for _, item := range items {
		if item.Issue != "" {
			rows = append(rows, []string{item.Name, strconv.Itoa(item.Version), item.State, item.Issue, "-"})
			continue
		}
		rows = append(rows, []string{item.Name, strconv.Itoa(item.Version), item.State,
			fmt.Sprintf("%s (%s)", item.Disk.Path, wslGiB(item.Disk.LengthBytes)),
			fmt.Sprintf("%s (%s)", wslVolume(item.Disk), wslGiB(item.Disk.FreeBytes))})
	}
	return printWSLTable(cmd.OutOrStdout(), rows)
}

// printWSLTable 左对齐打印表格，列间留两个空格，列宽按终端显示宽度计算。
// text/tabwriter 按码点计宽，而中文占两格，会让中文表头和单元格相对其他行偏移。
func printWSLTable(out io.Writer, rows [][]string) error {
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], runewidth.StringWidth(cell))
		}
	}
	for _, row := range rows {
		var line strings.Builder
		for i, cell := range row {
			line.WriteString(cell)
			// 末列不填充，避免行尾空白。
			if i+1 < len(row) {
				line.WriteString(strings.Repeat(" ", widths[i]-runewidth.StringWidth(cell)+2))
			}
		}
		if _, err := fmt.Fprintln(out, line.String()); err != nil {
			return err
		}
	}
	return nil
}

func wslAction(cmd *cobra.Command, input *bufio.Reader, name string, compact, yes, useJSON bool) error {
	if name == "" && (input == nil || yes) {
		return errors.New("请使用 --distro 指定发行版完整名称")
	}
	if compact && input == nil && !yes {
		return errors.New("非交互压缩需要 --yes 确认")
	}
	if name == "" {
		items, err := wsl.List(cmd.Context())
		if err != nil {
			return err
		}
		var candidates, labels []string
		for _, item := range items {
			if item.Version == 2 && item.Disk != nil && item.Issue == "" {
				candidates = append(candidates, item.Name)
				labels = append(labels, fmt.Sprintf("%q · %s · %s", item.Name, wslGiB(item.Disk.LengthBytes), item.Disk.Path))
			}
		}
		if len(candidates) == 0 {
			return errors.New("没有可压缩的 WSL 2 VHDX，可运行 dev wsl list 查看原因")
		}
		i, err := wslChoose(input, cmd.ErrOrStderr(), "选择发行版", labels)
		if err != nil || i < 0 {
			return err
		}
		name = candidates[i]
	}

	plan, err := wsl.BuildPlan(cmd.Context(), name)
	if err != nil {
		return err
	}
	if !compact {
		if useJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(plan)
		}
		return printWSLPlan(cmd.OutOrStdout(), plan)
	}

	if !yes {
		if err := printWSLPlan(cmd.ErrOrStderr(), plan); err != nil {
			return err
		}
		fmt.Fprint(cmd.ErrOrStderr(), "确认关停目标并压缩？[y/N] ")
		answer, err := input.ReadString('\n')
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil || !strings.EqualFold(strings.TrimSpace(answer), "y") {
			return err
		}
	}

	fmt.Fprintf(cmd.ErrOrStderr(), "正在压缩 %q；完成后会验证发行版启动。若刚停止发行版，等待 vhdmp 释放磁盘可能需要约 1 分钟。\n", plan.Target.Name)
	result, err := wsl.Compact(cmd.Context(), plan)
	if useJSON {
		return errors.Join(err, json.NewEncoder(cmd.OutOrStdout()).Encode(result))
	}
	if result.FreedBytes != nil {
		fmt.Fprintf(cmd.OutOrStdout(), "宿主卷可用空间变化：%+.2f GiB（%d 字节），当前可用 %s。\n",
			float64(*result.FreedBytes)/(1<<30), *result.FreedBytes, wslGiB(result.After.FreeBytes))
	}
	if result.BootVerified {
		fmt.Fprintln(cmd.OutOrStdout(), "已验证发行版可启动并读取根文件系统。")
	}
	return err
}

func printWSLPlan(out io.Writer, plan wsl.Plan) error {
	item := plan.Target
	elevation := "无需额外提权"
	if plan.RequiresElevation {
		elevation = "需要 Windows 管理员授权"
	}
	_, err := fmt.Fprintf(out, "发行版：%s（%s）\nVHDX：%s（%s）\n宿主卷：%s，可用 %s\n压缩方式：%s，%s\n压缩时会停止此发行版，并在完成后验证其能启动。\n",
		item.Name, item.State, item.Disk.Path, wslGiB(item.Disk.LengthBytes), wslVolume(item.Disk),
		wslGiB(item.Disk.FreeBytes), plan.Method, elevation)
	return err
}

func wslGiB(bytes uint64) string {
	return fmt.Sprintf("%.2f GiB", float64(bytes)/(1<<30))
}

func wslVolume(disk *wsl.Disk) string {
	if len(disk.VolumeMounts) == 0 {
		return disk.VolumeID
	}
	return strings.Join(disk.VolumeMounts, ", ")
}

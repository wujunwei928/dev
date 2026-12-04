package repo

// StatOptions 是一次统计的意图，零值即默认行为：默认深度（DefaultDepth）、
// 本地判定（零网络）、各组默认排序。
type StatOptions struct {
	// Depth 是目录发现深度：1 仅扫一级；更深层级时本身非 git 但子树（深度内）含仓库
	// 或 bare 的顶层目录视为容器目录并下钻（默认 2，即容器下钻一层）。<= 0 按 DefaultDepth 处理。
	Depth int
	// Fetch 为真即联网判定：采集前对每个仓库 fetch --prune 刷新远程缓存，fetch 失败的
	// 仓库带 ⚠ 远程未验证 标记（归类不受影响）。fetch 是本工具唯一的写操作；默认 false，零网络。
	Fetch bool
	// Sort 是分组内排序键；SortDefault 时各组用自己的默认键（见 sortGroupRepos）。
	Sort SortKey
}

// Stat 对 root 做一次仓库状态统计（GLOSSARY.md「统计」）并返回报告：
// 发现 → 可选的联网判定 → 采集（含重复 worktree 去重）→ 测量 → 归档，
// 调用顺序全部收在这里，调用者只需给出目标目录与意图。
// 仅 root 不可读时返回错误（此时不做任何 fetch）；单个仓库采集失败记为破损仓库、
// fetch 失败记为 ⚠ 远程未验证，都不使统计失败。只统计，不做任何修改
// （Fetch 时仅更新远程跟踪引用）。
func Stat(root string, opts StatOptions) (Report, error) {
	depth := opts.Depth
	if depth <= 0 {
		depth = DefaultDepth
	}
	d, err := discoverAll(root, depth)
	if err != nil {
		return Report{}, err
	}
	if opts.Fetch {
		d.fetchAll() // 联网判定：必须先于采集，本地判定读到的才是刷新后的远程跟踪引用
	}
	res := scan(root, d)
	res.measureSizes()
	return buildReport(res, opts.Sort), nil
}

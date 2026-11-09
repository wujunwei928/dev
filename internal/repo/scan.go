package repo

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// scanWorkers 是仓库级采集的并发度。
const scanWorkers = 8

// DefaultDepth 是默认扫描深度：顶层仓库 + 容器下钻一层，共两层。
const DefaultDepth = 2

// foundRepo 是发现阶段记录的一个仓库：磁盘路径与相对 root 的显示路径。
type foundRepo struct {
	dir string
	rel string // 相对 root 的正斜杠路径；容器子仓库形如 "xcx/app-a"
}

// Container 是容器目录（GLOSSARY.md）：本身非 git、子树内含仓库的顶层目录。
type Container struct {
	Name  string     // 容器目录名（顶层目录名）
	Repos []Snapshot // 子树内全部子仓库快照，Name 带 "容器/" 前缀
}

// ScanResult 是 Scan 的产出、BuildReport 的全部输入：
// 顶层仓库、容器（子仓库快照原样保留，归类与"已同步不逐条列出"的抑制由报告层决定）、
// 非 git 顶层目录。
type ScanResult struct {
	Repos      []Snapshot  // 顶层仓库（Name 为一级目录名）
	NonGit     []string    // 非 git 且子树无仓库的顶层目录名
	Containers []Container // 容器目录
}

// containerPlan 是发现阶段的一个容器规划：顶层目录名 + 子树内发现的仓库。
type containerPlan struct {
	name  string
	repos []foundRepo
}

// discoverAll 发现 root 下至多 depth 层的仓库与容器规划，Scan 与 FetchRoot
// 共用同一发现逻辑（保证 fetch 与统计看到同一批仓库）。只做文件系统判断，不调 git。
func discoverAll(root string, depth int) (top []foundRepo, plans []containerPlan, nonGit []string, err error) {
	if depth < 1 {
		depth = 1
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("读取目录 %s: %w", root, err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		dir := filepath.Join(root, name)
		if isGitDir(dir) {
			top = append(top, foundRepo{dir: dir, rel: name})
			continue
		}
		var subs []foundRepo
		if depth > 1 {
			discover(dir, name, depth-1, &subs)
		}
		if len(subs) == 0 {
			nonGit = append(nonGit, name)
			continue
		}
		plans = append(plans, containerPlan{name: name, repos: subs})
	}
	return top, plans, nonGit, nil
}

// Scan 扫描 root 下至多 depth 层：depth 1 仅扫一级（容器不下钻）；
// 更深层级时本身非 git 但子树（深度内）含仓库的顶层目录视为容器，
// 递归采集其子仓库（默认 DefaultDepth = 2，即容器下钻一层）；其余顶层目录计入 nonGit。
// 不进入任何仓库内部。只统计，不做任何修改。输出按名字排序保证确定。
func Scan(root string, depth int) (ScanResult, error) {
	var res ScanResult
	top, plans, nonGit, err := discoverAll(root, depth)
	if err != nil {
		return res, err
	}
	res.NonGit = nonGit

	// 采集阶段：全部仓库并发快照（顶层 + 容器子仓库），顺序与发现顺序一致。
	all := append([]foundRepo{}, top...)
	for _, p := range plans {
		all = append(all, p.repos...)
	}
	snapshots, err := collectAll(all)
	if err != nil {
		return res, err
	}

	res.Repos = append([]Snapshot{}, snapshots[:len(top)]...)
	idx := len(top)
	for _, p := range plans {
		end := idx + len(p.repos)
		res.Containers = append(res.Containers, Container{
			Name:  p.name,
			Repos: append([]Snapshot{}, snapshots[idx:end]...),
		})
		idx = end
	}

	sort.Slice(res.Repos, func(a, b int) bool { return res.Repos[a].Name < res.Repos[b].Name })
	sort.Slice(res.Containers, func(a, b int) bool { return res.Containers[a].Name < res.Containers[b].Name })
	for i := range res.Containers {
		subs := res.Containers[i].Repos
		sort.Slice(subs, func(a, b int) bool { return subs[a].Name < subs[b].Name })
	}
	sort.Strings(res.NonGit)
	return res, nil
}

// discover 递归发现 dir 子树内的 git 仓库：budget 为 dir 下还能下钻的层数，
// rel 为 dir 相对 root 的正斜杠路径。仓库是统计单元，不进入其内部；
// 无法读取的目录按其中无仓库处理。
func discover(dir, rel string, budget int, out *[]foundRepo) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		child := filepath.Join(dir, name)
		childRel := rel + "/" + name
		if isGitDir(child) {
			*out = append(*out, foundRepo{dir: child, rel: childRel})
			continue
		}
		if budget > 1 {
			discover(child, childRel, budget-1, out)
		}
	}
}

// collectAll 并发采集快照（worker 池限流），结果顺序与输入一致；任一仓库失败即返回错误。
func collectAll(repos []foundRepo) ([]Snapshot, error) {
	snapshots := make([]Snapshot, len(repos))
	errs := make([]error, len(repos))
	sem := make(chan struct{}, scanWorkers)
	var wg sync.WaitGroup

	for i, fr := range repos {
		wg.Add(1)
		go func(i int, fr foundRepo) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			snapshots[i], errs[i] = collect(fr.dir, fr.rel)
		}(i, fr)
	}
	wg.Wait()

	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return snapshots, nil
}

// isGitDir 判断目录是否为 git 仓库：.git 存在即可（目录或 linked worktree 的文件）。
func isGitDir(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// collect 在单个仓库上执行本地判定的 git 采集，不接触网络。
func collect(dir, name string) (Snapshot, error) {
	snap := Snapshot{Name: name, Path: dir}

	out, err := gitOut(dir, "remote")
	if err != nil {
		return snap, fmt.Errorf("采集 %s 远程配置: %w", name, err)
	}
	snap.HasRemote = strings.TrimSpace(out) != ""

	// rev-parse 在零提交仓库（unborn HEAD）上失败：分支留空，跳过推送判定，
	// 完整的零提交口径由后续票（#13）补齐。
	if branch, err := gitOut(dir, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		snap.Branch = strings.TrimSpace(branch)
		snap.fillPushState(dir)
	}

	status, err := gitOut(dir, "status", "--porcelain")
	if err != nil {
		return snap, fmt.Errorf("采集 %s 工作区状态: %w", name, err)
	}
	for _, line := range strings.Split(status, "\n") {
		if len(line) < 2 {
			continue
		}
		x, y := line[0], line[1]
		switch {
		case x == '?':
			snap.Untracked++
		case x != ' ':
			snap.Staged++
		case y != ' ':
			snap.Modified++
		}
	}
	return snap, nil
}

// fillPushState 用 for-each-ref 填充当前分支的 upstream 与领先数（本地判定）。
func (s *Snapshot) fillPushState(dir string) {
	out, err := gitOut(dir, "for-each-ref",
		"--format=%(upstream:short)\t%(upstream:track)",
		"refs/heads/"+s.Branch)
	if err != nil {
		return
	}
	fields := strings.SplitN(strings.TrimSpace(out), "\t", 2)
	upstream := fields[0]
	track := ""
	if len(fields) == 2 {
		// upstream:track 形如 "[ahead 1]"、"[behind 2]"、"[ahead 1, behind 2]"、"[gone]"，
		// 同步时为空。剥掉方括号再解析。
		track = strings.Trim(fields[1], "[]")
	}
	// upstream 配置存在但 remote-tracking 引用已消失（gone）：视为未推送。
	s.HasUpstream = upstream != "" && track != "gone"
	s.Ahead = parseAhead(track)
}

// parseAhead 解析 track 形如 "ahead 3"、"behind 2"、"ahead 1, behind 2"。
func parseAhead(track string) int {
	for _, part := range strings.Split(track, ",") {
		if n, ok := strings.CutPrefix(strings.TrimSpace(part), "ahead "); ok {
			count, err := strconv.Atoi(strings.TrimSpace(n))
			if err == nil {
				return count
			}
		}
	}
	return 0
}

// gitOut 在 dir 下执行 git 子命令，返回标准输出。
func gitOut(dir string, args ...string) (string, error) {
	full := append([]string{"-C", dir}, args...)
	cmd := exec.Command("git", full...)
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(exitErr.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}

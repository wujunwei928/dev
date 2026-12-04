package repo

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// scanWorkers 是仓库级采集的并发度。
const scanWorkers = 8

// DefaultDepth 是默认扫描深度：顶层仓库 + 容器下钻一层，共两层。
const DefaultDepth = 2

// foundRepo 是发现阶段记录的一个仓库：磁盘路径、相对 root 的显示路径，
// 以及联网判定时随 discovery.fetchAll 写入的 fetch 失败标记。
type foundRepo struct {
	dir         string
	rel         string // 相对 root 的正斜杠路径；容器子仓库形如 "xcx/app-a"
	fetchFailed bool   // 联网判定时 fetch 失败（⚠ 远程未验证），随发现项带进快照
}

// container 是容器目录（GLOSSARY.md）：本身非 git、子树内含仓库的顶层目录。
type container struct {
	Name      string     // 容器目录名（顶层目录名）
	Repos     []Snapshot // 子树内全部子仓库快照，Name 带 "容器/" 前缀
	SizeBytes int64      // 容器整个目录（含全部子仓库）的字节数，measureSizes 填写
}

// scanResult 是采集的产出、归档的全部输入：
// 顶层仓库、容器（子仓库快照原样保留，归类与"已同步不逐条列出"的抑制由报告层决定）、
// 非 git 顶层目录、bare 仓库跳过计数、跳过的重复 worktree 视图名单。
// 由 scan 产出，measureSizes 补齐大小后交给 buildReport。
type scanResult struct {
	Repos      []Snapshot  // 顶层仓库（Name 为一级目录名）
	NonGit     []string    // 非 git 且子树无仓库的顶层目录名（bare 仓库不算在内，嵌套同理）
	Containers []container // 容器目录（子树仅含 bare 仓库的顶层目录也是 0 子仓库容器）
	Bare       int         // bare 仓库跳过计数（顶层 + 容器内嵌套；不参与分组，也不算非 git 目录）

	// WorktreeSkipped 是去重跳过的 linked worktree 显示名（主仓在同场扫描且工作区
	// 干净的重复视图，见 dedupeWorktrees）；不计仓库数、不进分组，仅提示行与 JSON 名单。
	WorktreeSkipped []string

	bareDirs      []string // 顶层 bare 仓库目录名（仅大小计算用；嵌套 bare 已含在容器整体大小内，不重复计）
	topLevelBytes int64    // 顶层条目（仓库+容器+bare+非git）大小合计，measureSizes 填写
	root          string   // 被统计的目标目录：measureSizes 拼容器/bare/非git 路径、报告的 Root 取自这里
}

// containerPlan 是发现阶段的一个容器规划：顶层目录名 + 子树内发现的仓库。
type containerPlan struct {
	name  string
	repos []foundRepo
}

// discovery 是一次目录发现的结果（discoverAll）：联网判定（fetchAll）与采集（scan）
// 共用同一份，fetch 与统计看到同一批仓库。
type discovery struct {
	top        []foundRepo
	plans      []containerPlan
	nonGit     []string
	bareDirs   []string // 顶层 bare 仓库目录名
	nestedBare []string // 容器内嵌套的 bare 仓库
}

// discoverAll 发现 root 下至多 depth 层的仓库与容器规划：depth 1 仅扫一级（容器不下钻）；
// 更深层级时本身非 git 但子树（深度内）含仓库或 bare 的顶层目录视为容器
// （默认 DefaultDepth = 2，即容器下钻一层）；bare 仓库跳过并单独计数，不下钻也不算
// 非 git 目录——顶层与嵌套同口径（嵌套 bare 计入 nestedBare，其大小已含在所属容器整体
// 大小内，不再单独累计）；其余顶层目录计入 nonGit。不进入任何仓库内部。
// 只做文件系统判断，不调 git；调用方保证 depth >= 1。
func discoverAll(root string, depth int) (discovery, error) {
	var d discovery
	entries, err := os.ReadDir(root)
	if err != nil {
		return d, fmt.Errorf("读取目录 %s: %w", root, err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		dir := filepath.Join(root, name)
		if isGitDir(dir) {
			d.top = append(d.top, foundRepo{dir: dir, rel: name})
			continue
		}
		if isBareDir(dir) {
			d.bareDirs = append(d.bareDirs, name)
			continue
		}
		var subs []foundRepo
		var subBare []string
		if depth > 1 {
			discover(dir, name, depth-1, &subs, &subBare)
		}
		if len(subs) == 0 && len(subBare) == 0 {
			d.nonGit = append(d.nonGit, name)
			continue
		}
		// 子树内含仓库或 bare 仓库即为容器（bare 不算非 git，与顶层口径一致；
		// 仅含 bare 的容器没有子仓库条目，大小照常按容器整体计入总占用）。
		d.plans = append(d.plans, containerPlan{name: name, repos: subs})
		d.nestedBare = append(d.nestedBare, subBare...)
	}
	return d, nil
}

// scan 对一次发现结果并发采集全部仓库（顶层 + 容器子仓库）并做重复 worktree 去重，
// 不进入任何仓库内部。单个仓库采集失败捕获为破损仓库（CollectErr），不中止采集；
// 联网判定的 fetch 失败标记随发现项带进快照。只统计，不做任何修改。
// 输出按名字排序保证确定。
func scan(root string, d discovery) scanResult {
	var res scanResult
	res.root = root
	res.NonGit = d.nonGit
	res.Bare = len(d.bareDirs) + len(d.nestedBare)
	res.bareDirs = d.bareDirs

	// 采集阶段：全部仓库并发快照（顶层 + 容器子仓库），顺序与发现顺序一致。
	all := append([]foundRepo{}, d.top...)
	for _, p := range d.plans {
		all = append(all, p.repos...)
	}
	snapshots := collectAll(all)

	// worktree 去重（GLOSSARY.md）：主仓索引跨顶层与容器统一建立，再按段过滤，
	// 保持顶层/容器的分段对齐。
	mains := commonDirsOfMains(snapshots)
	res.Repos = filterWorktrees(snapshots[:len(d.top)], mains, &res.WorktreeSkipped)
	idx := len(d.top)
	for _, p := range d.plans {
		end := idx + len(p.repos)
		kept := filterWorktrees(snapshots[idx:end], mains, &res.WorktreeSkipped)
		res.Containers = append(res.Containers, container{
			Name:  p.name,
			Repos: kept,
		})
		idx = end
	}
	sort.Strings(res.WorktreeSkipped)

	sort.Slice(res.Repos, func(a, b int) bool { return res.Repos[a].Name < res.Repos[b].Name })
	sort.Slice(res.Containers, func(a, b int) bool { return res.Containers[a].Name < res.Containers[b].Name })
	for i := range res.Containers {
		subs := res.Containers[i].Repos
		sort.Slice(subs, func(a, b int) bool { return subs[a].Name < subs[b].Name })
	}
	sort.Strings(res.NonGit)
	return res
}

// commonDirsOfMains 建立主仓索引：采集成功且非 worktree 的快照按 commonDir 记录，
// 供 worktree 判定"主仓是否在同一场扫描内"（顶层与容器内不限层级）。
func commonDirsOfMains(snaps []Snapshot) map[string]bool {
	mains := make(map[string]bool, len(snaps))
	for _, s := range snaps {
		if s.CollectErr == "" && !s.IsWorktree && s.commonDir != "" {
			mains[s.commonDir] = true
		}
	}
	return mains
}

// filterWorktrees 过滤段内重复的 linked worktree：主仓在同场扫描（mains 命中）且
// 工作区干净（无 staged/modified/untracked；stash 与分支状态为主仓共享事实，由主仓行
// 表达）的 worktree 是重复视图，跳过并记名；脏 worktree 与主仓不在场的 worktree 保留
// ——前者有独有的未提交内容（删目录即丢失），后者是同库在场内的唯一视图。
func filterWorktrees(seg []Snapshot, mains map[string]bool, skipped *[]string) []Snapshot {
	kept := make([]Snapshot, 0, len(seg))
	for _, s := range seg {
		if s.IsWorktree && s.commonDir != "" && s.CollectErr == "" &&
			mains[s.commonDir] && s.DirtyFiles() == 0 {
			*skipped = append(*skipped, s.Name)
			continue
		}
		kept = append(kept, s)
	}
	return kept
}

// discover 递归发现 dir 子树内的 git 仓库与 bare 仓库：budget 为 dir 下还能下钻的
// 层数，rel 为 dir 相对 root 的正斜杠路径。仓库是统计单元，不进入其内部；
// bare 与顶层同口径——计数（记入 bare）、不下钻、不计非 git；
// 无法读取的目录按其中无仓库处理。
func discover(dir, rel string, budget int, out *[]foundRepo, bare *[]string) {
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
		if isBareDir(child) {
			*bare = append(*bare, childRel)
			continue
		}
		if budget > 1 {
			discover(child, childRel, budget-1, out, bare)
		}
	}
}

// collectAll 并发采集快照（worker 池限流），结果顺序与输入一致。
// 单个仓库采集失败不中止整场扫描：错误捕获进该仓库快照的 CollectErr
// （破损仓库，如 .git 为空目录 git 不认），其余仓库照常采集，由报告层单独汇总。
// 发现项上的 fetch 失败标记随快照带出（⚠ 远程未验证）。
func collectAll(repos []foundRepo) []Snapshot {
	snapshots := make([]Snapshot, len(repos))
	jobs := make([]func(), len(repos))
	for i, fr := range repos {
		jobs[i] = func() {
			snap, err := collect(fr.dir, fr.rel)
			if err != nil {
				snap.CollectErr = err.Error()
			}
			snap.FetchFailed = fr.fetchFailed
			snapshots[i] = snap
		}
	}
	parallel(scanWorkers, jobs)
	return snapshots
}

// isGitDir 判断目录是否为 git 仓库：.git 存在即可（目录或 linked worktree 的文件）。
func isGitDir(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// isBareDir 判断目录是否为 bare 仓库：无 .git 子项，直接含 HEAD 文件与 objects/refs 目录。
func isBareDir(dir string) bool {
	if fi, err := os.Stat(filepath.Join(dir, "HEAD")); err != nil || fi.IsDir() {
		return false
	}
	for _, sub := range []string{"objects", "refs"} {
		fi, err := os.Stat(filepath.Join(dir, sub))
		if err != nil || !fi.IsDir() {
			return false
		}
	}
	return true
}

// collect 在单个仓库上执行本地判定的 git 采集，不接触网络。
func collect(dir, name string) (Snapshot, error) {
	snap := Snapshot{Name: name, Path: dir, Branches: []Branch{}}

	out, err := gitOut(dir, "remote")
	if err != nil {
		return snap, fmt.Errorf("采集 %s 远程配置: %w", name, err)
	}
	snap.HasRemote = strings.TrimSpace(out) != ""

	snap.fillGitIdentity(dir)
	snap.fillHeadState(dir)
	snap.fillBranches(dir)
	snap.fillStash(dir)
	snap.fillCommitStats(dir)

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

// fillGitIdentity 采集 git 目录身份：--git-dir 与 --git-common-dir 规范化为绝对
// 路径后不相等即为 linked worktree（与主仓共享对象库的重复检出）；commonDir 作为
// 同库去重键（主仓的 commonDir 即其 .git 目录）。失败保持零值——去重按普通仓库处理。
func (s *Snapshot) fillGitIdentity(dir string) {
	gd, errG := gitOut(dir, "rev-parse", "--git-dir")
	cd, errC := gitOut(dir, "rev-parse", "--git-common-dir")
	if errG != nil || errC != nil {
		return
	}
	s.commonDir = absGitDir(dir, strings.TrimSpace(cd))
	s.IsWorktree = absGitDir(dir, strings.TrimSpace(gd)) != s.commonDir
}

// absGitDir 把 rev-parse 输出的 git 路径规范化为绝对路径（相对输出按仓库根拼接），
// 统一分隔符后比较，避免同一路径因 / 与 \ 或相对绝对写法被误判为不同。
func absGitDir(dir, p string) string {
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return filepath.Clean(p)
}

// fillHeadState 采集 HEAD 状态：分支名、detached、零提交（unborn HEAD）。
func (s *Snapshot) fillHeadState(dir string) {
	if _, err := gitOut(dir, "rev-parse", "--verify", "-q", "HEAD"); err != nil {
		// 零提交（unborn HEAD）：无推送判定，分支名取 symbolic-ref（尽力而为）。
		s.ZeroCommits = true
		if b, err := gitOut(dir, "symbolic-ref", "--short", "HEAD"); err == nil {
			s.Branch = strings.TrimSpace(b)
		}
		return
	}
	b, err := gitOut(dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return
	}
	s.Branch = strings.TrimSpace(b)
	if s.Branch != "HEAD" {
		return
	}
	// detached HEAD：分支列显示短哈希；提交是否可达任一远程跟踪引用决定归档。
	s.Detached = true
	if sha, err := gitOut(dir, "rev-parse", "--short", "HEAD"); err == nil {
		s.Branch = strings.TrimSpace(sha)
	}
	if out, err := gitOut(dir, "branch", "-r", "--contains", "HEAD"); err == nil {
		s.DetachedPushed = strings.TrimSpace(out) != ""
	}
}

// fillBranches 用 for-each-ref 采集所有本地分支的 upstream 与领先数（本地判定），
// 并派生当前分支的展示用快照值（HasUpstream/Ahead）。
func (s *Snapshot) fillBranches(dir string) {
	out, err := gitOut(dir, "for-each-ref",
		"--format=%(refname:short)\t%(upstream:short)\t%(upstream:track)",
		"refs/heads/")
	if err != nil {
		return
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		fields := strings.SplitN(line, "\t", 3)
		b := Branch{Name: fields[0]}
		track := ""
		if len(fields) > 1 {
			b.HasUpstream = fields[1] != ""
		}
		if len(fields) > 2 {
			// upstream:track 形如 "[ahead 1]"、"[ahead 1, behind 2]"、"[gone]"，同步时为空。
			// 本机 git 不支持 tracknobracket 原子，剥掉方括号再解析。
			track = strings.Trim(fields[2], "[]")
		}
		// upstream 配置存在但 remote-tracking 引用已消失（gone）：视为未推送。
		if track == "gone" {
			b.HasUpstream = false
		}
		b.Ahead, b.Behind = parseTrack(track)
		s.Branches = append(s.Branches, b)
		if b.HasUpstream {
			s.Behind += b.Behind // 落后只对有 upstream 的分支有意义，累计为仓库级标记
		}
		if !s.Detached && b.Name == s.Branch {
			s.HasUpstream, s.Ahead = b.HasUpstream, b.Ahead
		}
	}
}

// fillCommitStats 采集 HEAD 可达提交总数与最后活动时间（HEAD 的 committer 时间）。
// 零提交仓库两者保持零值。
func (s *Snapshot) fillCommitStats(dir string) {
	if s.ZeroCommits {
		return
	}
	if out, err := gitOut(dir, "rev-list", "--count", "HEAD"); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(out)); err == nil {
			s.CommitCount = n
		}
	}
	if out, err := gitOut(dir, "show", "-s", "--format=%cI", "HEAD"); err == nil {
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(out)); err == nil {
			s.LastActivity = ActivityTime(t)
		}
	}
}

// fillStash 统计 stash 条目数（行内附加标记，非空计入未提交变更）。
func (s *Snapshot) fillStash(dir string) {
	out, err := gitOut(dir, "stash", "list")
	if err != nil {
		return
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line != "" {
			s.Stash++
		}
	}
}

// parseTrack 解析 track 形如 "ahead 3"、"behind 2"、"ahead 1, behind 2"，
// 返回领先与落后提交数（未提及或 gone 均为 0）。
func parseTrack(track string) (ahead, behind int) {
	for _, part := range strings.Split(track, ",") {
		part = strings.TrimSpace(part)
		if n, ok := strings.CutPrefix(part, "ahead "); ok {
			if count, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
				ahead = count
			}
		}
		if n, ok := strings.CutPrefix(part, "behind "); ok {
			if count, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
				behind = count
			}
		}
	}
	return ahead, behind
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

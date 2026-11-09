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

// Scan 扫描 root 的直接子目录：git 仓库并发采集快照，bare 仓库跳过并计数，
// 其余目录计入 nonGit。只统计，不做任何修改。仓库按名字排序保证输出确定。
func Scan(root string) (snapshots []Snapshot, nonGit []string, bare int, err error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("读取目录 %s: %w", root, err)
	}

	type result struct {
		snap Snapshot
		err  error
	}
	results := make([]result, len(entries))
	sem := make(chan struct{}, scanWorkers)
	var wg sync.WaitGroup

	for i, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		dir := filepath.Join(root, name)
		if !isGitDir(dir) {
			if isBareDir(dir) {
				bare++
				continue
			}
			nonGit = append(nonGit, name)
			continue
		}
		wg.Add(1)
		go func(i int, dir, name string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			snap, err := collect(dir, name)
			results[i] = result{snap, err}
		}(i, dir, name)
	}
	wg.Wait()

	for _, r := range results {
		if r.err != nil {
			return nil, nil, 0, r.err
		}
		if r.snap.Name != "" {
			snapshots = append(snapshots, r.snap)
		}
	}
	sort.Slice(snapshots, func(a, b int) bool { return snapshots[a].Name < snapshots[b].Name })
	sort.Strings(nonGit)
	return snapshots, nonGit, bare, nil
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

	snap.fillHeadState(dir)
	snap.fillBranches(dir)
	snap.fillStash(dir)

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
		b.Ahead = parseAhead(track)
		s.Branches = append(s.Branches, b)
		if !s.Detached && b.Name == s.Branch {
			s.HasUpstream, s.Ahead = b.HasUpstream, b.Ahead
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

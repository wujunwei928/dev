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

// Scan 扫描 root 的直接子目录：git 仓库并发采集快照，其余目录计入 nonGit。
// 只统计，不做任何修改。仓库按名字排序保证输出确定。
func Scan(root string) (snapshots []Snapshot, nonGit []string, err error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, nil, fmt.Errorf("读取目录 %s: %w", root, err)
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
			return nil, nil, r.err
		}
		if r.snap.Name != "" {
			snapshots = append(snapshots, r.snap)
		}
	}
	sort.Slice(snapshots, func(a, b int) bool { return snapshots[a].Name < snapshots[b].Name })
	sort.Strings(nonGit)
	return snapshots, nonGit, nil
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

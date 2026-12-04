// Package fixture 用真实 git 构造测试仓库树（Stat 行为测试与 cmd 的 --json 契约测试共用）。
// 所有 git 调用走隔离配置（GIT_CONFIG_NOSYSTEM + 临时全局配置），
// 保证 fixture 行为与本机 git 配置（autocrlf、签名等）无关。
package fixture

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Tree 在临时目录下布局：Root 是被扫描的目标目录，裸 origin 仓放在 Root 之外不被扫描。
// 后续票（#13/#14/#16）在此扩展更多场景构造器。
type Tree struct {
	TB   testing.TB
	Root string // 被扫描的目标目录

	// CommitDate 非空（RFC3339）时，后续构造器的 commit 使用该时间作为
	// author/committer 时间（最后活动时间排序场景）。用完置回空串。
	CommitDate string

	tmp    string // 临时目录根，Root 与 remotes/ 的父目录
	config string // 隔离的 git 全局配置文件
}

// NewTree 建立空的目标目录树。
func NewTree(t *testing.T) *Tree {
	t.Helper()
	tmp := t.TempDir()
	tr := &Tree{
		TB:     t,
		tmp:    tmp,
		Root:   filepath.Join(tmp, "root"),
		config: filepath.Join(tmp, "gitconfig"),
	}
	if err := os.MkdirAll(tr.Root, 0o755); err != nil {
		t.Fatalf("创建扫描目录失败: %v", err)
	}
	// 固定提交身份与默认分支名，与机器配置解耦。
	cfg := "[user]\n\tname = dev-fixture\n\temail = dev-fixture@local\n[init]\n\tdefaultBranch = main\n"
	if err := os.WriteFile(tr.config, []byte(cfg), 0o644); err != nil {
		t.Fatalf("写入隔离 git 配置失败: %v", err)
	}
	return tr
}

// CleanSynced 造"已同步"仓库：main 已推送到 origin，工作区干净。
func (tr *Tree) CleanSynced(name string) string {
	tr.TB.Helper()
	return tr.pushed(name)
}

// Unpushed 造"未推送"仓库：已推送一次，再产生一个仅本地的提交（领先 1，工作区干净）。
func (tr *Tree) Unpushed(name string) string {
	tr.TB.Helper()
	repo := tr.pushed(name)
	tr.write(repo, "local-only.txt", "本地提交\n")
	tr.git(repo, "add", ".")
	tr.git(repo, "commit", "-m", "local only")
	return repo
}

// NoRemote 造"无远程"仓库：有提交但从未配置 remote。
func (tr *Tree) NoRemote(name string) string {
	tr.TB.Helper()
	return tr.initRepo(name)
}

// Dirty 造"未提交变更"仓库：已推送，但工作区同时有 staged/modified/untracked 各一处。
func (tr *Tree) Dirty(name string) string {
	tr.TB.Helper()
	return tr.DirtyN(name, 1)
}

// DirtyN 造"脏文件数可控"的"未提交变更"仓库：已推送，另有 staged/modified 各一处
// 与 n 个 untracked 文件（脏文件数 = n+2，脏文件数排序场景）。
func (tr *Tree) DirtyN(name string, untracked int) string {
	tr.TB.Helper()
	repo := tr.pushed(name)
	tr.write(repo, "staged.txt", "已暂存\n")
	tr.git(repo, "add", "staged.txt")
	tr.write(repo, "README.md", "工作区修改\n") // 覆盖已跟踪文件，不暂存
	for i := 0; i < untracked; i++ {
		tr.write(repo, fmt.Sprintf("untracked-%d.txt", i), "未跟踪\n")
	}
	return repo
}

// SyncedSized 造"已同步"仓库：提交一个 fileBytes 字节的不可压缩 payload 文件
// （大小排序场景，.git 对象不缩小），共 commits 个提交（其余为空提交），
// 推送后工作区干净。
func (tr *Tree) SyncedSized(name string, fileBytes, commits int) string {
	tr.TB.Helper()
	repo := tr.initRepo(name)
	tr.writeBytes(repo, "payload.bin", payload(fileBytes))
	tr.git(repo, "add", ".")
	tr.git(repo, "commit", "-m", "payload")
	for i := 1; i < commits; i++ {
		tr.git(repo, "commit", "--allow-empty", "-m", fmt.Sprintf("extra %d", i))
	}
	tr.pushOrigin(name, repo)
	return repo
}

// UnpushedBranches 造"多分支未推送"仓库：main 已推送，另有两条无 upstream 的功能分支
// （feat-new 带本地提交，feat-empty 只是指针），当前分支切回 main 且工作区干净。
func (tr *Tree) UnpushedBranches(name string) string {
	tr.TB.Helper()
	repo := tr.pushed(name)
	tr.git(repo, "checkout", "-b", "feat-new")
	tr.write(repo, "feat.txt", "功能分支提交\n")
	tr.git(repo, "add", ".")
	tr.git(repo, "commit", "-m", "feat work")
	tr.git(repo, "checkout", "-b", "feat-empty")
	tr.git(repo, "checkout", "main")
	return repo
}

// DetachedSynced 造"已同步的 detached"仓库：detach 在已推送提交上，工作区干净，
// 分支也全部已推送——detached 本身不构成未推送。
func (tr *Tree) DetachedSynced(name string) string {
	tr.TB.Helper()
	repo := tr.pushed(name)
	tr.git(repo, "checkout", "--detach", "HEAD")
	return repo
}

// DetachedUnpushed 造"未推送的 detached"仓库：分支全部已推送，但 detached HEAD
// 上有一个不可达任何远程的提交——未推送仅由 detached 信号触发。
func (tr *Tree) DetachedUnpushed(name string) string {
	tr.TB.Helper()
	repo := tr.pushed(name)
	tr.git(repo, "checkout", "--detach", "HEAD")
	tr.write(repo, "detached.txt", "仅存在于 detached HEAD 的提交\n")
	tr.git(repo, "add", ".")
	tr.git(repo, "commit", "-m", "detached only")
	return repo
}

// EmptyNoRemote 造"零提交×无远程"仓库：init 后从未提交，工作区干净。
func (tr *Tree) EmptyNoRemote(name string) string {
	tr.TB.Helper()
	return tr.emptyRepo(name)
}

// EmptyRemoteClean 造"零提交×有远程×工作区干净"仓库：init + remote add，无提交无文件。
// 远程指向不存在的本地路径即可——本地判定不接触网络，零提交仓库也无推送判定。
func (tr *Tree) EmptyRemoteClean(name string) string {
	tr.TB.Helper()
	repo := tr.emptyRepo(name)
	tr.git(repo, "remote", "add", "origin", filepath.ToSlash(filepath.Join(tr.tmp, "remotes", name+".git")))
	return repo
}

// EmptyRemoteDirty 造"零提交×有远程×工作区有文件"仓库：两个 untracked 文件。
func (tr *Tree) EmptyRemoteDirty(name string) string {
	tr.TB.Helper()
	repo := tr.EmptyRemoteClean(name)
	tr.write(repo, "idea.md", "未提交的想法\n")
	tr.write(repo, "main.go", "package main\n")
	return repo
}

// StashOnly 造"stash 非空、其余干净"仓库：已推送，修改已跟踪文件后 stash。
func (tr *Tree) StashOnly(name string) string {
	tr.TB.Helper()
	repo := tr.pushed(name)
	tr.write(repo, "README.md", "改动待藏\n")
	tr.git(repo, "stash", "push", "-m", "wip")
	return repo
}

// Bare 造一个 bare 仓库目录（Root 直接子级，统计时应跳过并单独计数）。
func (tr *Tree) Bare(name string) string {
	tr.TB.Helper()
	dir := filepath.Join(tr.Root, name)
	tr.git(tr.Root, "init", "--bare", "-b", "main", dir)
	return dir
}

// UnreachableRemote 造"远程不可达"仓库：已推送（本地判定已同步），随后 remote 指向不存在的本地路径。
// --fetch 模式下 fetch 立即失败（⚠ 远程未验证），归类仍按本地数据（已同步）。
func (tr *Tree) UnreachableRemote(name string) string {
	tr.TB.Helper()
	repo := tr.pushed(name)
	tr.git(repo, "remote", "set-url", "origin",
		filepath.ToSlash(filepath.Join(tr.tmp, "remotes", "nonexistent-"+name+".git")))
	return repo
}

// UnreachableRemoteDirty 造"工作区脏 × 远程不可达"仓库：UnreachableRemote 基础上
// 加一个 untracked 文件（fetch 失败且归档未提交变更的双重标记场景）。
func (tr *Tree) UnreachableRemoteDirty(name string) string {
	tr.TB.Helper()
	repo := tr.UnreachableRemote(name)
	tr.write(repo, "untracked.txt", "未跟踪\n")
	return repo
}

// Behind 造"落后 n"仓库：已推送后追加 n 个提交并推上去，再把本地 main 重置回
// 推送前的位置——本地领先 0、落后 n，工作区干净（本地判定已同步，仅带落后标记）。
func (tr *Tree) Behind(name string, n int) string {
	tr.TB.Helper()
	repo := tr.pushed(name)
	for i := 0; i < n; i++ {
		tr.write(repo, fmt.Sprintf("remote-%d.txt", i), "远程新提交\n")
		tr.git(repo, "add", ".")
		tr.git(repo, "commit", "-m", fmt.Sprintf("remote %d", i))
	}
	tr.git(repo, "push", "origin", "main")
	tr.git(repo, "reset", "--hard", fmt.Sprintf("HEAD~%d", n))
	return repo
}

// BehindBranches 造"多分支落后"仓库：main 与 feat 各落后 1
// （仓库级 behind 累计口径 = 各有 upstream 分支的 behind 之和）。
func (tr *Tree) BehindBranches(name string) string {
	tr.TB.Helper()
	repo := tr.Behind(name, 1) // main 落后 1
	tr.git(repo, "checkout", "-b", "feat")
	tr.write(repo, "feat.txt", "功能分支提交\n")
	tr.git(repo, "add", ".")
	tr.git(repo, "commit", "-m", "feat work")
	tr.git(repo, "push", "-u", "origin", "feat")
	tr.git(repo, "reset", "--hard", "HEAD~1") // feat 落后 1
	tr.git(repo, "checkout", "main")
	return repo
}

// RemoteBranchDeleted 造"远程分支已消失"仓库：已推送（本地缓存仍显示已同步），
// 随后在裸 origin 上删除 main 引用。任何 fetch --prune 都会修剪掉过期的
// remote-tracking 引用使判定变为未推送，是"是否真的执行了 fetch"的行为探针。
func (tr *Tree) RemoteBranchDeleted(name string) string {
	tr.TB.Helper()
	repo := tr.pushed(name)
	origin := filepath.Join(tr.tmp, "remotes", name+".git")
	tr.git(origin, "update-ref", "-d", "refs/heads/main")
	return repo
}

// BrokenGit 造"破损仓库"目录：内含仅一个空 .git/ 目录——发现阶段按 .git 条目
// 认作仓库，但 git 无法识别（缺 HEAD/objects/refs），采集必失败。
func (tr *Tree) BrokenGit(name string) string {
	tr.TB.Helper()
	dir := filepath.Join(tr.Root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		tr.TB.Fatalf("创建破损仓库目录失败: %v", err)
	}
	return dir
}

// NonGitDir 造一个非 git 子目录（内含普通文件）。
func (tr *Tree) NonGitDir(name string) string {
	tr.TB.Helper()
	dir := filepath.Join(tr.Root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		tr.TB.Fatalf("创建非 git 目录失败: %v", err)
	}
	tr.write(dir, "note.txt", "不是仓库\n")
	return dir
}

// DefaultTree 造齐四种仓库 + 一个非 git 目录，返回被扫描根目录。
func DefaultTree(t *testing.T) string {
	t.Helper()
	tr := NewTree(t)
	tr.CleanSynced("synced")
	tr.Unpushed("unpushed")
	tr.NoRemote("no-remote")
	tr.Dirty("dirty")
	tr.NonGitDir("notes")
	return tr.Root
}

// ContainerTree 造两层结构场景：容器 xcx/ 下四个子仓库（已同步/无远程/未推送/脏），
// 顶层另有一个已同步仓库与一个非 git 目录。返回被扫描根目录。
func ContainerTree(t *testing.T) string {
	t.Helper()
	tr := NewTree(t)
	tr.Container("xcx")
	tr.CleanSynced("xcx/app-clean")
	tr.NoRemote("xcx/app-local")
	tr.Unpushed("xcx/app-ahead")
	tr.Dirty("xcx/app-dirty")
	tr.CleanSynced("top-synced")
	tr.NonGitDir("notes")
	return tr.Root
}

// NestedTree 造三层结构场景：outer/mid/deep 是无远程仓库（默认两层深度发现不了），
// 顶层另有一个非 git 目录。返回被扫描根目录。
func NestedTree(t *testing.T) string {
	t.Helper()
	tr := NewTree(t)
	tr.NoRemote("outer/mid/deep")
	tr.NonGitDir("notes")
	return tr.Root
}

// Container 造容器目录（GLOSSARY.md）：本身非 git、直接子目录中将放置仓库的顶层目录。
// 子仓库用现有构造器带正斜杠子路径放入，如 tr.CleanSynced("xcx/app-a")。
func (tr *Tree) Container(name string) string {
	tr.TB.Helper()
	dir := filepath.Join(tr.Root, filepath.FromSlash(name))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		tr.TB.Fatalf("创建容器目录失败: %v", err)
	}
	return dir
}

// emptyRepo 在 Root 下建一个零提交仓库（unborn main），不配置远程。
func (tr *Tree) emptyRepo(name string) string {
	tr.TB.Helper()
	dir := filepath.Join(tr.Root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		tr.TB.Fatalf("创建仓库目录失败: %v", err)
	}
	tr.git(dir, "init", "-b", "main")
	return dir
}

// initRepo 在 Root 下建一个有单次提交的仓库（main 分支），不配置远程。
func (tr *Tree) initRepo(name string) string {
	tr.TB.Helper()
	dir := filepath.Join(tr.Root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		tr.TB.Fatalf("创建仓库目录失败: %v", err)
	}
	tr.git(dir, "init", "-b", "main")
	tr.write(dir, "README.md", "hello\n")
	tr.git(dir, "add", ".")
	tr.git(dir, "commit", "-m", "init")
	return dir
}

// pushed 建仓库并推送到专属裸 origin（-u 建立 upstream），工作区干净。
func (tr *Tree) pushed(name string) string {
	tr.TB.Helper()
	repo := tr.initRepo(name)
	tr.pushOrigin(name, repo)
	return repo
}

// pushOrigin 为 repo 建立专属裸 origin 并推送 main（-u 建立 upstream）。
func (tr *Tree) pushOrigin(name, repo string) {
	tr.TB.Helper()
	origin := filepath.Join(tr.tmp, "remotes", name+".git")
	if err := os.MkdirAll(origin, 0o755); err != nil {
		tr.TB.Fatalf("创建裸 origin 失败: %v", err)
	}
	tr.git(origin, "init", "--bare", "-b", "main")
	// 本地路径远程，离线可用；正斜杠避免 Windows 反斜杠歧义。
	tr.git(repo, "remote", "add", "origin", filepath.ToSlash(origin))
	tr.git(repo, "push", "-u", "origin", "main")
}

// payload 生成 n 字节确定性不可压缩内容（大小排序场景防 .git 压缩扰动）。
func payload(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*131 + i/251)
	}
	return b
}

// UnpushedN 造"未推送且领先 n 个提交"仓库：pushed 后追加 n 个仅本地提交（工作区干净）。
func (tr *Tree) UnpushedN(name string, n int) string {
	tr.TB.Helper()
	repo := tr.pushed(name)
	for i := 0; i < n; i++ {
		tr.write(repo, fmt.Sprintf("local-%d.txt", i), "本地提交\n")
		tr.git(repo, "add", ".")
		tr.git(repo, "commit", "-m", fmt.Sprintf("local %d", i))
	}
	return repo
}

// WorktreeOf 为主仓 mainDir（绝对路径，可在 Root 外）在相对 Root 的 path 处检出
// 一个 linked worktree，停在新分支 branch（自主仓当前 HEAD 创建），工作区干净。
// 用于 worktree 去重场景：path 放容器子路径即得 "容器/wt" 形态的子仓库。
func (tr *Tree) WorktreeOf(mainDir, path, branch string) string {
	tr.TB.Helper()
	wt := filepath.Join(tr.Root, filepath.FromSlash(path))
	// 正斜杠避免 Windows 反斜杠歧义；目标目录由 git 创建，父目录（容器）需先存在。
	if err := os.MkdirAll(filepath.Dir(wt), 0o755); err != nil {
		tr.TB.Fatalf("创建 worktree 父目录失败: %v", err)
	}
	tr.git(mainDir, "worktree", "add", "-b", branch, filepath.ToSlash(wt))
	return wt
}

// PushedOutside 在扫描根之外（tr.tmp 下）造一个"已同步"仓库并返回绝对路径：
// worktree 孤儿场景（主仓不在扫描范围内）用——主仓必须在 Root 外才能验证保留规则。
func (tr *Tree) PushedOutside(name string) string {
	tr.TB.Helper()
	repo := filepath.Join(tr.tmp, "outside", name)
	if err := os.MkdirAll(repo, 0o755); err != nil {
		tr.TB.Fatalf("创建仓库目录失败: %v", err)
	}
	tr.git(repo, "init", "-b", "main")
	tr.write(repo, "README.md", "hello\n")
	tr.git(repo, "add", ".")
	tr.git(repo, "commit", "-m", "init")
	tr.pushOrigin(name, repo)
	return repo
}

// Write 在 dir 下写一个文件（未跟踪即制造脏工作区，如让保留的 worktree 带独有变更）。
func (tr *Tree) Write(dir, name, content string) {
	tr.TB.Helper()
	tr.write(dir, name, content)
}

// git 在 dir 下执行 git 命令，失败即中止测试。
func (tr *Tree) git(dir string, args ...string) {
	tr.TB.Helper()
	full := append([]string{"-C", dir}, args...)
	cmd := exec.Command("git", full...)
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+tr.config,
	)
	if tr.CommitDate != "" {
		cmd.Env = append(cmd.Env,
			"GIT_COMMITTER_DATE="+tr.CommitDate,
			"GIT_AUTHOR_DATE="+tr.CommitDate,
		)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		tr.TB.Fatalf("git %s 失败: %v\n%s", strings.Join(full, " "), err, out)
	}
}

// write 在 dir 下写一个文件，失败即中止测试。
func (tr *Tree) write(dir, name, content string) {
	tr.TB.Helper()
	tr.writeBytes(dir, name, []byte(content))
}

// writeBytes 在 dir 下写字节内容，失败即中止测试。
func (tr *Tree) writeBytes(dir, name string, b []byte) {
	tr.TB.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
		tr.TB.Fatalf("写入文件 %s 失败: %v", name, err)
	}
}

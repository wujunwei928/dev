// Package fixture 用真实 git 构造测试仓库树（接缝 A 集成测试专用）。
// 所有 git 调用走隔离配置（GIT_CONFIG_NOSYSTEM + 临时全局配置），
// 保证 fixture 行为与本机 git 配置（autocrlf、签名等）无关。
package fixture

import (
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
	repo := tr.pushed(name)
	tr.write(repo, "staged.txt", "已暂存\n")
	tr.git(repo, "add", "staged.txt")
	tr.write(repo, "README.md", "工作区修改\n") // 覆盖已跟踪文件，不暂存
	tr.write(repo, "untracked.txt", "未跟踪\n")
	return repo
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
	origin := filepath.Join(tr.tmp, "remotes", name+".git")
	if err := os.MkdirAll(origin, 0o755); err != nil {
		tr.TB.Fatalf("创建裸 origin 失败: %v", err)
	}
	tr.git(origin, "init", "--bare", "-b", "main")
	// 本地路径远程，离线可用；正斜杠避免 Windows 反斜杠歧义。
	tr.git(repo, "remote", "add", "origin", filepath.ToSlash(origin))
	tr.git(repo, "push", "-u", "origin", "main")
	return repo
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
	out, err := cmd.CombinedOutput()
	if err != nil {
		tr.TB.Fatalf("git %s 失败: %v\n%s", strings.Join(full, " "), err, out)
	}
}

// write 在 dir 下写一个文件，失败即中止测试。
func (tr *Tree) write(dir, name, content string) {
	tr.TB.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		tr.TB.Fatalf("写入文件 %s 失败: %v", name, err)
	}
}

package repo_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wujunwei928/dev/internal/repo"
	"github.com/wujunwei928/dev/internal/repo/fixture"
)

// 本文件只经包接口 Stat 断言行为（接口即测试面）：fixture 用真实 git 造场景，
// 断言落在类型化的 Report 上。--json 这一种呈现的键集契约由 cmd 包的测试把守。

// stat 执行一次统计（默认本地判定，opts.Fetch 为联网判定），失败即中止测试。
func stat(t *testing.T, root string, opts repo.StatOptions) repo.Report {
	t.Helper()
	r, err := repo.Stat(root, opts)
	if err != nil {
		t.Fatalf("Stat(%s, %+v) 失败: %v", root, opts, err)
	}
	return r
}

// groupOf 取指定 key 的分组（节序固定，见 TestStatDefaultTree），缺失即失败。
func groupOf(t *testing.T, r repo.Report, key string) repo.Group {
	t.Helper()
	for _, g := range r.Groups {
		if g.Key == key {
			return g
		}
	}
	t.Fatalf("报告缺少分组 %q", key)
	return repo.Group{}
}

// repoIn 在分组里按名字找仓库快照，找不到即失败。
func repoIn(t *testing.T, g repo.Group, name string) repo.Snapshot {
	t.Helper()
	for _, s := range g.Repos {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("分组 %q 缺少仓库 %q，实际: %q", g.Key, name, orderOf(g))
	return repo.Snapshot{}
}

// branchOf 按名字取分支明细，找不到即失败。
func branchOf(t *testing.T, s repo.Snapshot, name string) repo.Branch {
	t.Helper()
	for _, b := range s.Branches {
		if b.Name == name {
			return b
		}
	}
	t.Fatalf("仓库 %q 缺少分支 %q，实际: %+v", s.Name, name, s.Branches)
	return repo.Branch{}
}

// containerOf 按名字取容器汇总行，找不到即失败。
func containerOf(t *testing.T, r repo.Report, name string) repo.ContainerStat {
	t.Helper()
	for _, c := range r.Containers {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("报告缺少容器 %q，实际: %+v", name, r.Containers)
	return repo.ContainerStat{}
}

// orderOf 提取分组下仓库快照的 name 序列（断言条目集合与排序用）。
func orderOf(g repo.Group) []string {
	names := make([]string, 0, len(g.Repos))
	for _, s := range g.Repos {
		names = append(names, s.Name)
	}
	return names
}

// adviceHas 判断建议列表里是否有包含 substr 的条目。
func adviceHas(r repo.Report, substr string) bool {
	return slices.ContainsFunc(r.Advice, func(a string) bool { return strings.Contains(a, substr) })
}

// wantEq 断言相等；类型由 got 推断，整数字面量自动适配 int 与 int64。
func wantEq[T comparable](t *testing.T, ctx string, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("%s = %v, want %v", ctx, got, want)
	}
}

// wantNames 断言名字序列完全相等（含顺序）；want 为空即断言空清单。
func wantNames(t *testing.T, ctx string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s = %q, want %q", ctx, got, want)
	}
}

// TestStatDefaultTree 以零值选项统计 fixture 仓库树（四种仓库 + 非 git 目录）：
// 四类各归其位、节序固定、Root 回传。零值即默认行为（默认深度、本地判定、各组默认排序）。
func TestStatDefaultTree(t *testing.T) {
	root := fixture.DefaultTree(t)
	r := stat(t, root, repo.StatOptions{})

	wantEq(t, "Root", r.Root, root)
	wantEq(t, "Sort", r.Sort, "default")
	wantEq(t, "Bare", r.Bare, 0)

	// 分组节序固定：已同步 → 未推送 → 未提交变更 → 无远程。
	keys := make([]string, 0, len(r.Groups))
	for _, g := range r.Groups {
		keys = append(keys, g.Key)
	}
	wantNames(t, "分组节序", keys, "synced", "unpushed", "dirty", "no-remote")

	// ✅已同步：已推送、工作区干净
	g := groupOf(t, r, "synced")
	wantEq(t, "synced label", g.Label, "已同步")
	wantEq(t, "synced count", g.Count, 1)
	s := repoIn(t, g, "synced")
	wantEq(t, "synced branch", s.Branch, "main")
	wantEq(t, "synced hasRemote", s.HasRemote, true)
	wantEq(t, "synced hasUpstream", s.HasUpstream, true)
	wantEq(t, "synced ahead", s.Ahead, 0)
	wantEq(t, "synced staged", s.Staged, 0)
	wantEq(t, "synced modified", s.Modified, 0)
	wantEq(t, "synced untracked", s.Untracked, 0)

	// ⚠️未推送：领先 1，工作区干净
	g = groupOf(t, r, "unpushed")
	wantEq(t, "unpushed label", g.Label, "未推送")
	wantEq(t, "unpushed count", g.Count, 1)
	s = repoIn(t, g, "unpushed")
	wantEq(t, "unpushed ahead", s.Ahead, 1)
	wantEq(t, "unpushed staged", s.Staged, 0)
	wantEq(t, "unpushed untracked", s.Untracked, 0)

	// 📝未提交变更：staged/modified/untracked 各 1，无未推送提交
	g = groupOf(t, r, "dirty")
	wantEq(t, "dirty label", g.Label, "未提交变更")
	wantEq(t, "dirty count", g.Count, 1)
	s = repoIn(t, g, "dirty")
	wantEq(t, "dirty ahead", s.Ahead, 0)
	wantEq(t, "dirty staged", s.Staged, 1)
	wantEq(t, "dirty modified", s.Modified, 1)
	wantEq(t, "dirty untracked", s.Untracked, 1)

	// 🚨无远程
	g = groupOf(t, r, "no-remote")
	wantEq(t, "no-remote label", g.Label, "无远程")
	wantEq(t, "no-remote count", g.Count, 1)
	wantEq(t, "no-remote hasRemote", repoIn(t, g, "no-remote").HasRemote, false)

	// 📌非 git 目录单独计数
	wantEq(t, "nonGit count", r.NonGit.Count, 1)
	wantNames(t, "nonGit dirs", r.NonGit.Dirs, "notes")
}

// TestStatNonPositiveDepth Depth 为 0 或负数时等同零值（默认深度 2：容器下钻一层），
// 调用方不必先判空。若不做归一化，0 会一路传到发现阶段变成"不下钻"，容器消失——
// 本树正是靠这一点与默认深度区分；"仅扫一级"的对照见 TestStatDepthOne（Depth 1）。
func TestStatNonPositiveDepth(t *testing.T) {
	root := fixture.ContainerTree(t)
	for _, depth := range []int{0, -1} {
		r := stat(t, root, repo.StatOptions{Depth: depth})
		wantNames(t, "nonGit dirs", r.NonGit.Dirs, "notes")
		wantEq(t, "containers", len(r.Containers), 1)
		wantEq(t, "summary repos", r.Summary.Repos, 5) // top-synced + 容器 4 子仓库
	}
}

// TestStatUnreadableRoot 只有目标目录不可读才让统计失败（GLOSSARY.md 统计）：
// 发现阶段读不到目录即返回错误，本地判定与联网判定同理。
func TestStatUnreadableRoot(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for _, fetch := range []bool{false, true} {
		if _, err := repo.Stat(missing, repo.StatOptions{Fetch: fetch}); err == nil {
			t.Fatalf("Stat(不存在的目录, Fetch=%v) 应失败", fetch)
		}
	}
}

// TestStatBranchScope（#13）推送判定覆盖所有本地分支，输出附分支明细；detached HEAD 双向归档。
func TestStatBranchScope(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.UnpushedBranches("multi-branch")
	tr.DetachedSynced("detached-ok")
	tr.DetachedUnpushed("detached-local")
	r := stat(t, tr.Root, repo.StatOptions{})

	// ⚠️未推送：multi-branch 与 detached-local；detached-ok 不在此组
	g := groupOf(t, r, "unpushed")
	wantEq(t, "unpushed count", g.Count, 2)
	multi := repoIn(t, g, "multi-branch")
	wantEq(t, "multi-branch 当前分支", multi.Branch, "main")

	// 分支明细：main 有 upstream 领先 0；两条功能分支无 upstream
	wantEq(t, "multi-branch 分支明细数", len(multi.Branches), 3)
	main := branchOf(t, multi, "main")
	wantEq(t, "main hasUpstream", main.HasUpstream, true)
	wantEq(t, "main ahead", main.Ahead, 0)
	for _, feat := range []string{"feat-new", "feat-empty"} {
		wantEq(t, feat+" hasUpstream", branchOf(t, multi, feat).HasUpstream, false)
	}

	// detached-local：未推送仅由 detached 信号触发（分支全部已推送）
	dl := repoIn(t, g, "detached-local")
	wantEq(t, "detached-local detached", dl.Detached, true)
	wantEq(t, "detached-local detachedPushed", dl.DetachedPushed, false)
	if b := branchOf(t, dl, "main"); !b.HasUpstream || b.Ahead != 0 {
		t.Fatalf("detached-local 的 main 分支不应未推送: %+v", b)
	}

	// ✅已同步：detached-ok（detach 在已推送提交上不构成未推送）
	g = groupOf(t, r, "synced")
	wantEq(t, "synced count", g.Count, 1)
	ok := repoIn(t, g, "detached-ok")
	wantEq(t, "detached-ok detached", ok.Detached, true)
	wantEq(t, "detached-ok detachedPushed", ok.DetachedPushed, true)
}

// TestStatEdgeArchive（#13）零提交三组合与 stash-only 的完整归档。
func TestStatEdgeArchive(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.EmptyNoRemote("empty-noremote")
	tr.EmptyRemoteClean("empty-remote")
	tr.EmptyRemoteDirty("empty-dirty")
	tr.StashOnly("stash-only")
	r := stat(t, tr.Root, repo.StatOptions{})

	// 🚨无远程：零提交×无远程（严重度优先于工作区状态）
	g := groupOf(t, r, "no-remote")
	wantEq(t, "no-remote count", g.Count, 1)
	wantEq(t, "empty-noremote zeroCommits", repoIn(t, g, "empty-noremote").ZeroCommits, true)

	// ✅已同步：零提交×有远程×工作区干净（无推送判定，无本地独有内容）
	g = groupOf(t, r, "synced")
	wantEq(t, "synced count", g.Count, 1)
	s := repoIn(t, g, "empty-remote")
	wantEq(t, "empty-remote zeroCommits", s.ZeroCommits, true)
	wantEq(t, "empty-remote branch", s.Branch, "main") // unborn 分支名

	// 📝未提交变更：零提交×有远程×工作区有文件；stash-only
	g = groupOf(t, r, "dirty")
	wantEq(t, "dirty count", g.Count, 2)
	s = repoIn(t, g, "empty-dirty")
	wantEq(t, "empty-dirty untracked", s.Untracked, 2)
	s = repoIn(t, g, "stash-only")
	wantEq(t, "stash-only stash", s.Stash, 1)
	wantEq(t, "stash-only untracked", s.Untracked, 0)
	wantEq(t, "stash-only modified", s.Modified, 0)

	// ⚠️未推送为空：零提交与 stash-only 都不触发推送判定
	wantEq(t, "unpushed count", groupOf(t, r, "unpushed").Count, 0)
}

// TestStatBareSkipped（#13）bare 仓库跳过并单独计数，不计入任何分组也不算非 git 目录。
func TestStatBareSkipped(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.NoRemote("normal")
	tr.Bare("mirror.git")
	tr.NonGitDir("notes")
	r := stat(t, tr.Root, repo.StatOptions{})

	wantEq(t, "bare", r.Bare, 1)
	wantEq(t, "no-remote count", groupOf(t, r, "no-remote").Count, 1)
	repoIn(t, groupOf(t, r, "no-remote"), "normal")     // normal 不受 bare 影响，照常归类
	wantNames(t, "nonGit dirs", r.NonGit.Dirs, "notes") // bare 不算非 git 目录
}

// TestStatContainerDrilldown 两层结构产出容器汇总（容器/子仓库数/无远程/未推提交/脏文件）；
// 容器内红牌子仓库以 容器/仓库 前缀进对应分类节；已同步子仓库只在容器汇总计数不逐条列出。
func TestStatContainerDrilldown(t *testing.T) {
	r := stat(t, fixture.ContainerTree(t), repo.StatOptions{})

	// 📦容器汇总：唯一容器 xcx，子仓库 4、无远程 1、未推提交 1、脏文件 3
	wantEq(t, "容器数", len(r.Containers), 1)
	c := containerOf(t, r, "xcx")
	wantEq(t, "container repos", c.Repos, 4)
	wantEq(t, "container noRemote", c.NoRemote, 1)
	wantEq(t, "container unpushedCommits", c.UnpushedCommits, 1)
	wantEq(t, "container dirtyFiles", c.DirtyFiles, 3)

	// ✅已同步：仅顶层 top-synced；容器内已同步子仓库不逐条出现
	wantNames(t, "synced 条目", orderOf(groupOf(t, r, "synced")), "top-synced")

	// 🚨无远程：子仓库带容器前缀
	wantNames(t, "no-remote 条目", orderOf(groupOf(t, r, "no-remote")), "xcx/app-local")

	// ⚠️未推送：子仓库领先 1
	g := groupOf(t, r, "unpushed")
	wantNames(t, "unpushed 条目", orderOf(g), "xcx/app-ahead")
	wantEq(t, "unpushed ahead", repoIn(t, g, "xcx/app-ahead").Ahead, 1)

	// 📝未提交变更：子仓库 staged/modified/untracked 各 1
	g = groupOf(t, r, "dirty")
	wantNames(t, "dirty 条目", orderOf(g), "xcx/app-dirty")
	s := repoIn(t, g, "xcx/app-dirty")
	wantEq(t, "dirty staged", s.Staged, 1)
	wantEq(t, "dirty modified", s.Modified, 1)
	wantEq(t, "dirty untracked", s.Untracked, 1)

	// 📌非git目录：容器 xcx 归容器汇总，不再按非 git 目录计
	wantNames(t, "nonGit dirs", r.NonGit.Dirs, "notes")
}

// TestStatDepthOne Depth 1 等同仅扫一级——容器不下钻，按普通非 git 目录计入。
func TestStatDepthOne(t *testing.T) {
	r := stat(t, fixture.ContainerTree(t), repo.StatOptions{Depth: 1})

	wantEq(t, "Depth 1 不应发现容器", len(r.Containers), 0)
	for _, key := range []string{"synced", "unpushed", "dirty", "no-remote"} {
		want := 0
		if key == "synced" {
			want = 1 // 仅顶层 top-synced，容器子仓库一律不可见
		}
		wantEq(t, key+" count", groupOf(t, r, key).Count, want)
	}
	wantNames(t, "synced 条目", orderOf(groupOf(t, r, "synced")), "top-synced")
	// 未下钻的容器与普通目录一并计入非 git 目录
	wantNames(t, "nonGit dirs", r.NonGit.Dirs, "notes", "xcx")
}

// TestStatDepthThree Depth 3 递归更深层，嵌套仓库各自成条目，容器汇总记在顶层容器；
// 默认深度（2）发现不了三层结构，外层目录按非 git 计。
func TestStatDepthThree(t *testing.T) {
	root := fixture.NestedTree(t)

	// 默认深度：deep 不可见，outer 无仓库可下钻，按非 git 目录计
	r := stat(t, root, repo.StatOptions{})
	wantEq(t, "默认深度不应发现容器", len(r.Containers), 0)
	wantEq(t, "no-remote count", groupOf(t, r, "no-remote").Count, 0)
	wantNames(t, "默认深度 nonGit dirs", r.NonGit.Dirs, "notes", "outer")

	// Depth 3：deep 以 outer/mid/deep 进无远程节；outer 成容器，不再计入非 git 目录
	r = stat(t, root, repo.StatOptions{Depth: 3})
	wantNames(t, "no-remote 条目", orderOf(groupOf(t, r, "no-remote")), "outer/mid/deep")
	wantEq(t, "容器数", len(r.Containers), 1)
	c := containerOf(t, r, "outer") // 汇总记在顶层容器
	wantEq(t, "container repos", c.Repos, 1)
	wantEq(t, "container noRemote", c.NoRemote, 1)
	wantNames(t, "Depth 3 nonGit dirs", r.NonGit.Dirs, "notes")
}

// TestStatBareInsideContainer（bare 判定下沉）容器下钻路径同样识别 bare 仓库——计入 bare 计数、
// 不下钻、不产生仓库条目、不算非 git，与顶层口径一致；容器内其余子仓库照常采集。
func TestStatBareInsideContainer(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("proj")
	tr.CleanSynced("proj/app")
	tr.Bare("proj/mirror.git") // 容器内的 bare：此前既不计数还被无谓下钻
	tr.Bare("top.git")         // 顶层 bare：口径对照
	r := stat(t, tr.Root, repo.StatOptions{})

	wantEq(t, "bare", r.Bare, 2) // 顶层 + 容器内各一个
	wantEq(t, "容器数", len(r.Containers), 1)
	wantEq(t, "container repos", containerOf(t, r, "proj").Repos, 1) // bare 不产生子仓库条目
	for _, key := range []string{"synced", "unpushed", "dirty", "no-remote"} {
		for _, name := range orderOf(groupOf(t, r, key)) {
			if strings.Contains(name, "mirror") {
				t.Fatalf("bare 仓库不应出现在分组 %q: %s", key, name)
			}
		}
	}
	wantEq(t, "nonGit count", r.NonGit.Count, 0)
}

// TestStatBareOnlySubtree（bare 判定下沉）子树内只有 bare 仓库的顶层目录不计 nonGit
// （与顶层口径一致：bare 不算非 git；含 git 数据的目录不该被当无 git 内容的垃圾提示删除），
// 成为 0 子仓库容器，大小照常计入总占用。
func TestStatBareOnlySubtree(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("mirrors")
	tr.Bare("mirrors/x.git")
	r := stat(t, tr.Root, repo.StatOptions{})

	wantEq(t, "bare", r.Bare, 1)
	wantEq(t, "nonGit count", r.NonGit.Count, 0)
	wantEq(t, "容器数", len(r.Containers), 1)
	c := containerOf(t, r, "mirrors") // 0 子仓库容器
	wantEq(t, "container repos", c.Repos, 0)
	if c.SizeBytes <= 0 {
		t.Fatalf("容器 sizeBytes = %d, want > 0（大小计入总占用）", c.SizeBytes)
	}
}

// TestStatBareAtDepth（bare 判定下沉 × Depth）更深层的 bare 仓库在递归深度内同样计数；
// 默认深度看不到的层级维持原口径（按非 git 目录计）。
func TestStatBareAtDepth(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("outer/mid")
	tr.Bare("outer/mid/mirror.git")

	// 默认深度（2）：mid 不下钻，outer 子树内既无仓库也无 bare → 非 git 目录
	r := stat(t, tr.Root, repo.StatOptions{})
	wantEq(t, "bare", r.Bare, 0)
	wantNames(t, "默认深度 nonGit dirs", r.NonGit.Dirs, "outer")

	// Depth 3：mirror.git 被识别为 bare 并计数，outer 不再计入非 git
	r = stat(t, tr.Root, repo.StatOptions{Depth: 3})
	wantEq(t, "bare", r.Bare, 1)
	wantEq(t, "nonGit count", r.NonGit.Count, 0)
}

// TestStatBrokenGitRepo（破损仓库）单个仓库采集失败不中止扫描——破损仓库单独计数并列出
// 路径与错误，不进四类分组、不计 nonGit/bare；其余仓库照常归类；统计仍成功
// （破损是数据不是工具失败）。
func TestStatBrokenGitRepo(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.BrokenGit("broken") // 空 .git 目录：发现认仓库，git 不认，采集必败
	tr.CleanSynced("fine") // 对照：健康仓库照常归类
	tr.NoRemote("local")
	tr.NonGitDir("notes")
	r := stat(t, tr.Root, repo.StatOptions{})

	// 破损仓库：计数 1，明细含名字、路径与采集错误
	wantEq(t, "broken count", r.Broken.Count, 1)
	if len(r.Broken.Repos) != 1 {
		t.Fatalf("broken repos 数量 = %d, want 1: %+v", len(r.Broken.Repos), r.Broken.Repos)
	}
	e := r.Broken.Repos[0]
	wantEq(t, "broken name", e.Name, "broken")
	wantEq(t, "broken path", e.Path, filepath.Join(tr.Root, "broken"))
	if !strings.Contains(e.Error, "git remote") {
		t.Fatalf("broken error = %q, want 含采集错误（git remote 失败）", e.Error)
	}

	// 四类分组不受影响：fine 已同步、local 无远程，破损仓库不出现在任何分组
	g := groupOf(t, r, "synced")
	wantEq(t, "synced count", g.Count, 1)
	fine := repoIn(t, g, "fine")
	wantEq(t, "no-remote count", groupOf(t, r, "no-remote").Count, 1)
	wantEq(t, "unpushed count", groupOf(t, r, "unpushed").Count, 0)
	wantEq(t, "dirty count", groupOf(t, r, "dirty").Count, 0)
	for _, key := range []string{"synced", "unpushed", "dirty", "no-remote"} {
		for _, name := range orderOf(groupOf(t, r, key)) {
			if name == "broken" {
				t.Fatalf("破损仓库不应进入分组 %q", key)
			}
		}
	}

	// 破损 ≠ 非git ≠ bare：nonGit 仅 notes，bare 为 0
	wantNames(t, "nonGit dirs", r.NonGit.Dirs, "notes")
	wantEq(t, "bare", r.Bare, 0)

	// 口径：仓库总数含破损（顶层条目，大小计入总占用）；可释放仅健康已同步仓库
	wantEq(t, "summary repos", r.Summary.Repos, 3)
	wantEq(t, "summary freeableBytes（破损不计入可释放）", r.Summary.FreeableBytes, fine.SizeBytes)
}

// TestStatBrokenInsideContainer（破损仓库 × 容器下钻）容器内破损子仓库同样单独计数（名字带容器前缀），
// 不进容器聚合的红牌口径（无远程/未推提交/脏文件）也不进四类分组；
// 容器内健康子仓库照常归类，扫描不中止。
func TestStatBrokenInsideContainer(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("xcx")
	tr.BrokenGit("xcx/app-broken")  // 容器内破损：此前会中止整场扫描
	tr.Unpushed("xcx/app-ahead")    // 红牌子仓库对照：照常进未推送节
	tr.CleanSynced("xcx/app-clean") // 已同步子仓库对照：照常被抑制仅计数
	tr.CleanSynced("top-synced")
	r := stat(t, tr.Root, repo.StatOptions{})

	// 破损子仓库以 容器/ 前缀进破损汇总
	wantEq(t, "broken count", r.Broken.Count, 1)
	if len(r.Broken.Repos) != 1 || r.Broken.Repos[0].Name != "xcx/app-broken" {
		t.Fatalf("broken 明细 = %+v, want 仅 xcx/app-broken", r.Broken.Repos)
	}

	// 容器聚合：repos 含破损子仓库，但红牌口径不含（破损 ≠ 无远程 ≠ 未推送 ≠ 脏）
	wantEq(t, "容器数", len(r.Containers), 1)
	c := containerOf(t, r, "xcx")
	wantEq(t, "container repos", c.Repos, 3)
	wantEq(t, "container noRemote", c.NoRemote, 0)
	wantEq(t, "container unpushedCommits", c.UnpushedCommits, 1) // 仅 app-ahead
	wantEq(t, "container dirtyFiles", c.DirtyFiles, 0)

	// 四类分组：app-ahead 进未推送；app-clean 抑制；破损不出现在任何分组
	wantNames(t, "unpushed 条目", orderOf(groupOf(t, r, "unpushed")), "xcx/app-ahead")
	wantEq(t, "synced count", groupOf(t, r, "synced").Count, 1) // 仅 top-synced
	wantEq(t, "no-remote count", groupOf(t, r, "no-remote").Count, 0)
	wantEq(t, "dirty count", groupOf(t, r, "dirty").Count, 0)

	// 破损子仓库不改变顶层口径：xcx 仍是容器，不算非 git
	wantEq(t, "nonGit count", r.NonGit.Count, 0)
}

// TestStatFetchUnreachableRemote（联网判定失败路径）不可达远程的仓库打 FetchFailed 标记
// （⚠ 远程未验证），归类仍按本地数据；单仓库 fetch 失败不阻塞其余仓库的扫描与归类。
func TestStatFetchUnreachableRemote(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.UnreachableRemote("broken-remote") // 远程不可达，本地判定已同步
	tr.CleanSynced("fine")                // 远程可达（本地裸仓）
	tr.NoRemote("offline")                // 无远程：fetch --all 空操作，不该有标记

	r := stat(t, tr.Root, repo.StatOptions{Fetch: true})

	// broken-remote：fetch 失败 → ⚠ 远程未验证，但归类不变（本地缓存仍显示已同步）
	g := groupOf(t, r, "synced")
	wantEq(t, "broken-remote fetchFailed", repoIn(t, g, "broken-remote").FetchFailed, true)
	// fine：可达远程照常归类，无标记；证明失败仓库没有阻塞整体扫描
	wantEq(t, "fine fetchFailed", repoIn(t, g, "fine").FetchFailed, false)
	// offline：无远程仓库 fetch 为空操作，不误打标记
	wantEq(t, "offline fetchFailed", repoIn(t, groupOf(t, r, "no-remote"), "offline").FetchFailed, false)
}

// TestStatFetchRefreshesTracking（联网判定成功路径，本地裸 origin 离线可达）：fetch --prune
// 刷新远程跟踪引用后，远程已消失的 main 被修剪（upstream gone），判定从未推送前缓存里的
// "已同步"变为"未推送"。若 fetch 未真正执行、或在本地判定之后才执行，本测试失败。
func TestStatFetchRefreshesTracking(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.RemoteBranchDeleted("stale-cache") // 远程 main 已删，本地缓存未刷新

	r := stat(t, tr.Root, repo.StatOptions{Fetch: true})

	s := repoIn(t, groupOf(t, r, "unpushed"), "stale-cache")
	wantEq(t, "stale-cache fetchFailed", s.FetchFailed, false)
	wantEq(t, "stale-cache hasUpstream", s.HasUpstream, false) // fetch --prune 修剪后 upstream gone
}

// TestStatFetchInsideContainer（联网判定 × 容器下钻）容器子仓库同样被 fetch 刷新——远程 main 已删的
// 子仓库经 fetch --prune 后从未推送前缓存的"已同步（不逐条列出）"变为"未推送"，
// 以 xcx/ 前缀出现在未推送节。若 fetch 漏掉容器子仓库，其缓存不刷新，本测试失败。
func TestStatFetchInsideContainer(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("xcx")
	tr.RemoteBranchDeleted("xcx/stale-sub")

	r := stat(t, tr.Root, repo.StatOptions{Fetch: true})

	s := repoIn(t, groupOf(t, r, "unpushed"), "xcx/stale-sub")
	wantEq(t, "xcx/stale-sub hasUpstream", s.HasUpstream, false)
	wantEq(t, "xcx/stale-sub fetchFailed", s.FetchFailed, false)
	// 容器汇总照常聚合该子仓库
	wantEq(t, "container repos", containerOf(t, r, "xcx").Repos, 1)
}

// TestStatDefaultModeNoFetch（本地判定零网络）：远程 main 已删的仓库在默认选项下判定不变（已同步）。
// 任何 git fetch --prune 都会修剪过期的 remote-tracking 引用使判定变为未推送；
// 判定维持"已同步"即证明默认模式没有执行任何 fetch（零网络调用）。
func TestStatDefaultModeNoFetch(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.RemoteBranchDeleted("stale-cache") // fetch 探针：若被 fetch 判定会变未推送
	tr.UnreachableRemote("broken-remote") // 标记探针：若被 fetch 会带失败标记

	r := stat(t, tr.Root, repo.StatOptions{})

	// 两个探针仓库都应照常按本地数据归类为已同步，且无 fetch 痕迹
	g := groupOf(t, r, "synced")
	for _, name := range []string{"stale-cache", "broken-remote"} {
		wantEq(t, name+" fetchFailed", repoIn(t, g, name).FetchFailed, false)
	}
}

// TestStatRepoMetrics（#15）每个仓库快照含 大小/提交数/最后活动。
// 提交数取 HEAD 可达提交数；最后活动取 HEAD 的 committer 时间（RFC3339）；
// 零提交仓库提交数为 0、最后活动为零值；大小为整个目录（含 .git）的字节数。
func TestStatRepoMetrics(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.CleanSynced("synced-1")
	tr.UnpushedN("many-commits", 4)             // 1 个已推 + 4 个本地 = 5 个提交
	tr.CommitDate = "2020-05-01T12:00:00+08:00" // 跨年提交：最后活动停在 2020
	tr.NoRemote("old-repo")
	tr.CommitDate = ""
	tr.EmptyRemoteClean("empty") // 零提交：无最后活动

	r := stat(t, tr.Root, repo.StatOptions{})

	s := repoIn(t, groupOf(t, r, "synced"), "synced-1")
	wantEq(t, "synced-1 commitCount", s.CommitCount, 1)
	wantEq(t, "synced-1 lastActivity 年份", time.Time(s.LastActivity).Year(), time.Now().Year())
	if s.SizeBytes <= 0 {
		t.Fatalf("synced-1 sizeBytes = %d, want > 0（含 .git）", s.SizeBytes)
	}

	m := repoIn(t, groupOf(t, r, "unpushed"), "many-commits")
	wantEq(t, "many-commits commitCount", m.CommitCount, 5)

	o := repoIn(t, groupOf(t, r, "no-remote"), "old-repo")
	wantEq(t, "old-repo lastActivity", time.Time(o.LastActivity).Format("2006-01-02"), "2020-05-01")

	e := repoIn(t, groupOf(t, r, "synced"), "empty")
	wantEq(t, "empty commitCount", e.CommitCount, 0)
	wantEq(t, "empty lastActivity 零值", time.Time(e.LastActivity).IsZero(), true)
}

// TestStatBehindCount（spec 故事 24）behind 落后数——%(upstream:track) 的 behind 值被解析并
// 在仓库与分支层给出；落后不影响归类（已推送且干净仍归已同步）。
func TestStatBehindCount(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Behind("lagging", 2)   // main 落后 2：已同步组，仅多一个落后标记
	tr.CleanSynced("current") // 落后 0
	r := stat(t, tr.Root, repo.StatOptions{})

	// lagging：仓库层 behind=2；分支层 main behind=2、ahead=0
	lag := repoIn(t, groupOf(t, r, "synced"), "lagging")
	wantEq(t, "lagging behind", lag.Behind, 2)
	b := branchOf(t, lag, "main")
	wantEq(t, "lagging main behind", b.Behind, 2)
	wantEq(t, "lagging main ahead", b.Ahead, 0)

	// current：behind=0
	wantEq(t, "current behind", repoIn(t, groupOf(t, r, "synced"), "current").Behind, 0)
}

// TestStatBehindAccumulates（spec 故事 24）behind 累计口径——仓库层 behind 为各有 upstream 分支的
// 落后数之和（main 落后 1 + feat 落后 1 = 2）。
func TestStatBehindAccumulates(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.BehindBranches("multi-lag")
	r := stat(t, tr.Root, repo.StatOptions{})

	s := repoIn(t, groupOf(t, r, "synced"), "multi-lag")
	wantEq(t, "multi-lag behind", s.Behind, 2)
	for _, name := range []string{"main", "feat"} {
		wantEq(t, "multi-lag "+name+" behind", branchOf(t, s, name).Behind, 1)
	}
}

// TestStatSummary（#15）顶部汇总——仓库总数（一级+容器内）、总占用（顶层条目合计，
// 每个顶层条目只算一次防容器双计）、可释放空间（已同步组合计）。
// 总占用做精确核算：顶层仓库 sizeBytes + 容器整体 sizeBytes + 非 git 目录字节数
// （fixture 的 notes/note.txt 内容字节数确定），若容器子仓库被双计则等式必不成立。
func TestStatSummary(t *testing.T) {
	r := stat(t, fixture.ContainerTree(t), repo.StatOptions{})

	sum := r.Summary
	wantEq(t, "summary repos", sum.Repos, 5) // top-synced + 容器 4 子仓库
	wantEq(t, "summary subRepos", sum.SubRepos, 4)
	wantEq(t, "summary containers", sum.Containers, 1)
	wantEq(t, "summary nonGitDirs", sum.NonGitDirs, 1)

	// 顶层条目精确核算：top-synced + xcx 整体 + notes
	topSize := repoIn(t, groupOf(t, r, "synced"), "top-synced").SizeBytes
	c := containerOf(t, r, "xcx")
	if c.SizeBytes <= 0 {
		t.Fatalf("容器 sizeBytes = %d, want > 0", c.SizeBytes)
	}
	wantEq(t, "summary totalBytes（顶层条目合计，容器子仓库不双计）",
		sum.TotalBytes, topSize+c.SizeBytes+int64(len("不是仓库\n")))

	// 可释放空间 = 已同步仓库合计，不限层级（GLOSSARY）：顶层已同步组 + 容器内
	// 被抑制不逐条列出的已同步子仓库（xcx/app-clean），容器汇总给出已同步大小。
	if c.SyncedBytes <= 0 {
		t.Fatalf("容器 syncedBytes = %d, want > 0（app-clean 已同步）", c.SyncedBytes)
	}
	wantEq(t, "summary freeableBytes（已同步仓库合计，不限层级）",
		sum.FreeableBytes, topSize+c.SyncedBytes)
}

// TestStatFreeableIncludesContainerSynced（可释放空间口径）FreeableBytes 含容器内被抑制的
// 已同步子仓库——精确等式 freeable = 顶层已同步组大小合计 + 各容器已同步大小合计；红牌子子仓库不参与。
func TestStatFreeableIncludesContainerSynced(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("a")
	tr.CleanSynced("a/sync-1")
	tr.CleanSynced("a/sync-2")
	tr.Dirty("a/dirty-1") // 红牌子子仓库：计入容器脏文件，不计入已同步大小
	tr.Container("b")
	tr.CleanSynced("b/sync-3")
	tr.CleanSynced("top-synced")
	r := stat(t, tr.Root, repo.StatOptions{})

	// 顶层已同步组仅 top-synced（容器内已同步子仓库被抑制不逐条列出）
	g := groupOf(t, r, "synced")
	wantNames(t, "synced 条目", orderOf(g), "top-synced")
	want := repoIn(t, g, "top-synced").SizeBytes

	wantEq(t, "容器数", len(r.Containers), 2)
	for _, c := range r.Containers {
		if c.SyncedBytes <= 0 {
			t.Fatalf("容器 %s syncedBytes = %d, want > 0", c.Name, c.SyncedBytes)
		}
		if c.SyncedBytes > c.SizeBytes {
			t.Fatalf("容器 %s syncedBytes %d 超过容器总大小 %d", c.Name, c.SyncedBytes, c.SizeBytes)
		}
		want += c.SyncedBytes
	}
	wantEq(t, "summary freeableBytes（顶层组 + 各容器已同步大小）", r.Summary.FreeableBytes, want)
}

// TestStatSortDefaults（#15）各组默认排序——已同步按大小降序、未推送按未推提交数降序、
// 未提交变更按脏文件数降序、无远程按最后活动时间降序（新→旧）。
// 仓库命名故意与期望顺序相反：若实现退化为按名排序，本测试失败。
func TestStatSortDefaults(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.CommitDate = "2021-03-04T10:00:00+08:00"
	tr.SyncedSized("zz-big", 2<<20, 1) // 大而旧
	tr.CommitDate = ""
	tr.SyncedSized("aa-small", 16<<10, 3) // 小而新、提交多

	tr.UnpushedN("zz-ahead3", 3)
	tr.UnpushedN("aa-ahead1", 1)

	tr.DirtyN("zz-dirty5", 3) // staged1+modified1+untracked3 = 5
	tr.DirtyN("aa-dirty2", 0) // staged1+modified1 = 2

	tr.CommitDate = "2020-06-07T09:00:00+08:00"
	tr.NoRemote("aa-old")
	tr.CommitDate = ""
	tr.NoRemote("zz-new")

	r := stat(t, tr.Root, repo.StatOptions{})

	wantNames(t, "synced 默认按大小降序", orderOf(groupOf(t, r, "synced")), "zz-big", "aa-small")
	wantNames(t, "unpushed 默认按未推提交数降序", orderOf(groupOf(t, r, "unpushed")), "zz-ahead3", "aa-ahead1")
	wantNames(t, "dirty 默认按脏文件数降序", orderOf(groupOf(t, r, "dirty")), "zz-dirty5", "aa-dirty2")
	wantNames(t, "no-remote 默认按最后活动降序", orderOf(groupOf(t, r, "no-remote")), "zz-new", "aa-old")
}

// TestStatSortOverride（#15）Sort 选项统一覆盖各组默认排序（含已同步组），
// 报告记录生效键。取值合法性由 ParseSortKey 负责，不在此重复。
func TestStatSortOverride(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.CommitDate = "2021-03-04T10:00:00+08:00"
	tr.SyncedSized("zz-big", 2<<20, 1) // 大、旧、1 提交
	tr.CommitDate = ""
	tr.SyncedSized("aa-small", 16<<10, 3) // 小、新、3 提交
	syncedOrder := func(r repo.Report) []string { return orderOf(groupOf(t, r, "synced")) }

	// 默认：按大小 [zz-big, aa-small]，Sort 记录 default
	r := stat(t, tr.Root, repo.StatOptions{})
	wantNames(t, "默认排序", syncedOrder(r), "zz-big", "aa-small")
	wantEq(t, "Sort", r.Sort, "default")

	// SortTime：统一按最后活动降序 [aa-small(新), zz-big(旧)]
	r = stat(t, tr.Root, repo.StatOptions{Sort: repo.SortTime})
	wantNames(t, "SortTime", syncedOrder(r), "aa-small", "zz-big")
	wantEq(t, "Sort", r.Sort, "time")

	// SortCommits：统一按提交数降序 [aa-small(3), zz-big(1)]
	r = stat(t, tr.Root, repo.StatOptions{Sort: repo.SortCommits})
	wantNames(t, "SortCommits", syncedOrder(r), "aa-small", "zz-big")

	// SortSize：与默认一致的显式覆盖
	r = stat(t, tr.Root, repo.StatOptions{Sort: repo.SortSize})
	wantNames(t, "SortSize", syncedOrder(r), "zz-big", "aa-small")
	wantEq(t, "Sort", r.Sort, "size")
}

// TestStatAdviceFreeableInsideContainer（可释放空间口径）可释放建议按 freeable>0 触发——
// 容器内有已同步子仓库而顶层已同步组为空时同样提示（可释放口径不限层级）。
func TestStatAdviceFreeableInsideContainer(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("xcx")
	tr.CleanSynced("xcx/sub-synced")
	r := stat(t, tr.Root, repo.StatOptions{})

	wantEq(t, "synced count", groupOf(t, r, "synced").Count, 0) // 顶层已同步组为空
	if !adviceHas(r, "已同步仓库可释放") {
		t.Fatalf("advice 缺少可释放提示（容器内已同步也应触发）: %q", r.Advice)
	}
}

// TestStatContainerFetchUnverified（#15 补齐，spec 故事 16 完整性）容器汇总的"远程未验证"计数
// 覆盖容器内 fetch 失败的子仓库——包括被抑制不逐条列出的已同步子仓库（其 ⚠ 标记在分组节不可见），
// 与已列出的红牌子仓库。
func TestStatContainerFetchUnverified(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("xcx")
	tr.UnreachableRemote("xcx/sub-synced")     // 已同步：被抑制不逐条列出，⚠ 只能靠容器计数可见
	tr.UnreachableRemoteDirty("xcx/sub-dirty") // 脏：逐条列出且带 ⚠，同时计入容器计数
	tr.CleanSynced("xcx/sub-fine")             // fetch 成功：不计数
	tr.UnreachableRemote("top-broken")         // 顶层仓库：不进容器计数

	r := stat(t, tr.Root, repo.StatOptions{Fetch: true})

	wantEq(t, "容器数", len(r.Containers), 1)
	wantEq(t, "container fetchUnverified", containerOf(t, r, "xcx").FetchUnverified, 2)

	// 被抑制的已同步子仓库不出现在分组节（其 ⚠ 由容器计数表达）
	for _, name := range orderOf(groupOf(t, r, "synced")) {
		if name == "xcx/sub-synced" {
			t.Fatalf("xcx/sub-synced 应被抑制不逐条列出")
		}
	}
	// 红牌子仓库照常逐条列出且带失败标记
	wantEq(t, "xcx/sub-dirty fetchFailed", repoIn(t, groupOf(t, r, "dirty"), "xcx/sub-dirty").FetchFailed, true)
}

// TestStatAdvice（#15）💡 确定性建议——纯规则生成、零主观内容，按严重度排列：
// 无远程计数 / 未推提交最多的容器 / 脏仓库计数 / 已同步可释放空间（--fetch 提醒）；
// 无可建议项时为空。
func TestStatAdvice(t *testing.T) {
	// top-synced + xcx(app-ahead 1 未推 / app-dirty / app-local)
	r := stat(t, fixture.ContainerTree(t), repo.StatOptions{})
	for _, want := range []string{
		"无远程仓库 1 个",
		"容器 xcx 有 1 个未推提交，清理前先处理",
		"未提交变更仓库 1 个",
		"已同步仓库可释放",
		"--fetch 验证远程仍在",
	} {
		if !adviceHas(r, want) {
			t.Fatalf("advice 缺少 %q，实际: %q", want, r.Advice)
		}
	}

	// 无仓库树：无建议
	tr := fixture.NewTree(t)
	tr.NonGitDir("notes")
	r = stat(t, tr.Root, repo.StatOptions{})
	wantEq(t, "空树 advice", len(r.Advice), 0)
}

// TestStatWorktreeDedupe（重复 worktree）linked worktree 与主仓同场扫描且工作区干净时是重复视图
// （分支与推送状态为主仓共享事实，由主仓行表达）——不进分组不计数，跳过名单单列；
// 脏 worktree 保留并带 IsWorktree 标记（删目录即丢其独有的未提交内容）。
func TestStatWorktreeDedupe(t *testing.T) {
	tr := fixture.NewTree(t)
	main := tr.UnpushedBranches("main-repo") // 未推送主仓：feat-new/feat-empty 无 upstream
	tr.WorktreeOf(main, "wt-dir/w-clean", "ticket/1")
	dirty := tr.WorktreeOf(main, "wt-dir/w-dirty", "ticket/2")
	tr.Write(dirty, "untracked.txt", "脏 worktree\n")
	r := stat(t, tr.Root, repo.StatOptions{})

	// 跳过名单：只有干净视图
	wantNames(t, "worktrees", r.Worktrees, "wt-dir/w-clean")

	// ⚠️未推送：主仓 + 脏 worktree 各一行，干净视图不重复出现
	g := groupOf(t, r, "unpushed")
	wantEq(t, "unpushed count", g.Count, 2)
	repoIn(t, g, "main-repo")
	for _, name := range orderOf(g) {
		if name == "wt-dir/w-clean" {
			t.Fatalf("干净 worktree 不应进分组: %q", name)
		}
	}
	wd := repoIn(t, g, "wt-dir/w-dirty")
	wantEq(t, "w-dirty isWorktree", wd.IsWorktree, true)
	wantEq(t, "w-dirty untracked", wd.Untracked, 1)

	// 汇总与容器：跳过视图不计仓库数、不虚增容器子仓库数
	wantEq(t, "summary repos", r.Summary.Repos, 2) // 主仓 + 脏 worktree
	wantEq(t, "container repos", containerOf(t, r, "wt-dir").Repos, 1)
}

// TestStatWorktreeOrphanKept（重复 worktree）主仓不在扫描范围内时，worktree 是同库在场内的唯一视图，
// 保留不跳过（新建分支无 upstream，归未推送）。
func TestStatWorktreeOrphanKept(t *testing.T) {
	tr := fixture.NewTree(t)
	// 主仓建在扫描根之外，扫描范围内只有它的 worktree
	mainDir := tr.PushedOutside("solo")
	tr.WorktreeOf(mainDir, "wt-dir/w-solo", "ticket/9")
	r := stat(t, tr.Root, repo.StatOptions{})

	// 主仓不在场：无跳过，worktree 作为唯一视图保留
	wantNames(t, "worktrees", r.Worktrees)
	g := groupOf(t, r, "unpushed")
	wantEq(t, "unpushed count", g.Count, 1)
	wantEq(t, "w-solo isWorktree", repoIn(t, g, "wt-dir/w-solo").IsWorktree, true)
}

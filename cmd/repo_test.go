package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/pflag"

	"github.com/wujunwei928/dev/internal/repo/fixture"
)

// TestMain 隔离 viper 配置：根命令的 PersistentPreRun 会在命令执行时触发 initConfig，
// 指向临时空配置，避免测试读写用户主目录的 ~/.dev.yaml。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "dev-cmd-cfg-")
	if err != nil {
		panic(err)
	}
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("{}\n"), 0o644); err != nil {
		panic(err)
	}
	cfgFile = cfg
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// runRepoJSON 执行 `dev repo --json [flags] <target>`，返回解码后的整份 JSON。
// 走通用 map 断言线格式（json tag 契约），不复用内部类型避免同义反复。
func runRepoJSON(t *testing.T, target string, flags ...string) map[string]any {
	t.Helper()

	// rootCmd 是包级单例，而 pflag 只在 flag 出现于命令行时才写绑定变量、跨 Execute 不重置，
	// 先前测试传过的 --fetch 会泄漏到后续测试（生产环境单进程只 Execute 一次，无此问题）。
	// 每次执行前显式把 repo 子命令的 flag 重置回默认值。
	if repoCmd, _, err := rootCmd.Find([]string{"repo"}); err == nil {
		repoCmd.Flags().VisitAll(func(f *pflag.Flag) {
			_ = f.Value.Set(f.DefValue)
		})
	}

	args := append([]string{"repo", "--json"}, flags...)
	args = append(args, target)
	var buf bytes.Buffer
	rootCmd.SetArgs(args)
	rootCmd.SetOut(&buf)
	rootCmd.SetErr(&buf)
	t.Cleanup(func() {
		rootCmd.SetArgs(nil)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	})

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("dev repo --json %s 失败: %v\n输出:\n%s", target, err, buf.String())
	}

	var out map[string]any
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("--json 输出不是合法 JSON: %v\n输出:\n%s", err, buf.String())
	}
	return out
}

// group 取指定 key 的分组，缺失即失败。
func group(t *testing.T, out map[string]any, key string) map[string]any {
	t.Helper()
	groups, ok := out["groups"].([]any)
	if !ok {
		t.Fatalf("输出缺少 groups 数组: %#v", out["groups"])
	}
	for _, g := range groups {
		m, ok := g.(map[string]any)
		if !ok {
			t.Fatalf("分组不是对象: %#v", g)
		}
		if m["key"] == key {
			return m
		}
	}
	t.Fatalf("缺少分组 %q，实际分组: %v", key, out["groups"])
	return nil
}

// reposOf 取分组下的仓库快照数组。
func reposOf(t *testing.T, g map[string]any) []map[string]any {
	t.Helper()
	raw, ok := g["repos"].([]any)
	if !ok {
		t.Fatalf("分组 %v 缺少 repos 数组: %#v", g["key"], g["repos"])
	}
	repos := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		m, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("仓库快照不是对象: %#v", r)
		}
		repos = append(repos, m)
	}
	return repos
}

func wantInt(t *testing.T, ctx string, got any, want int) {
	t.Helper()
	n, ok := got.(float64)
	if !ok || int(n) != want {
		t.Fatalf("%s = %v, want %d", ctx, got, want)
	}
}

// 接缝 A：fixture 仓库树（四种仓库 + 非 git 目录）端到端断言 --json 同构输出。
func TestRepoCmdJSON(t *testing.T) {
	root := fixture.DefaultTree(t)
	out := runRepoJSON(t, root)

	// 分组节序固定：已同步 → 未推送 → 未提交变更 → 无远程。
	var keys []string
	for _, g := range out["groups"].([]any) {
		keys = append(keys, g.(map[string]any)["key"].(string))
	}
	if want := []string{"synced", "unpushed", "dirty", "no-remote"}; !reflect.DeepEqual(keys, want) {
		t.Fatalf("分组节序 = %v, want %v", keys, want)
	}

	// ✅已同步
	g := group(t, out, "synced")
	if g["label"] != "已同步" {
		t.Fatalf("synced label = %v, want 已同步", g["label"])
	}
	wantInt(t, "synced count", g["count"], 1)
	repos := reposOf(t, g)
	if len(repos) != 1 {
		t.Fatalf("synced repos 数量 = %d, want 1", len(repos))
	}
	s := repos[0]
	if s["name"] != "synced" || s["branch"] != "main" {
		t.Fatalf("synced 快照 name/branch = %v/%v", s["name"], s["branch"])
	}
	if s["hasRemote"] != true || s["hasUpstream"] != true {
		t.Fatalf("synced 快照 hasRemote/hasUpstream = %v/%v", s["hasRemote"], s["hasUpstream"])
	}
	wantInt(t, "synced ahead", s["ahead"], 0)
	wantInt(t, "synced staged", s["staged"], 0)
	wantInt(t, "synced modified", s["modified"], 0)
	wantInt(t, "synced untracked", s["untracked"], 0)

	// ⚠️未推送：领先 1，工作区干净
	g = group(t, out, "unpushed")
	if g["label"] != "未推送" {
		t.Fatalf("unpushed label = %v, want 未推送", g["label"])
	}
	wantInt(t, "unpushed count", g["count"], 1)
	s = reposOf(t, g)[0]
	if s["name"] != "unpushed" {
		t.Fatalf("unpushed 快照 name = %v", s["name"])
	}
	wantInt(t, "unpushed ahead", s["ahead"], 1)
	wantInt(t, "unpushed staged", s["staged"], 0)
	wantInt(t, "unpushed untracked", s["untracked"], 0)

	// 📝未提交变更：staged/modified/untracked 各 1，无未推送提交
	g = group(t, out, "dirty")
	if g["label"] != "未提交变更" {
		t.Fatalf("dirty label = %v, want 未提交变更", g["label"])
	}
	wantInt(t, "dirty count", g["count"], 1)
	s = reposOf(t, g)[0]
	if s["name"] != "dirty" {
		t.Fatalf("dirty 快照 name = %v", s["name"])
	}
	wantInt(t, "dirty ahead", s["ahead"], 0)
	wantInt(t, "dirty staged", s["staged"], 1)
	wantInt(t, "dirty modified", s["modified"], 1)
	wantInt(t, "dirty untracked", s["untracked"], 1)

	// 🚨无远程
	g = group(t, out, "no-remote")
	if g["label"] != "无远程" {
		t.Fatalf("no-remote label = %v, want 无远程", g["label"])
	}
	wantInt(t, "no-remote count", g["count"], 1)
	s = reposOf(t, g)[0]
	if s["name"] != "no-remote" || s["hasRemote"] != false {
		t.Fatalf("no-remote 快照 name/hasRemote = %v/%v", s["name"], s["hasRemote"])
	}

	// 📌非 git 目录单独计数
	nonGit, ok := out["nonGit"].(map[string]any)
	if !ok {
		t.Fatalf("输出缺少 nonGit: %#v", out["nonGit"])
	}
	wantInt(t, "nonGit count", nonGit["count"], 1)
	if want := []any{"notes"}; !reflect.DeepEqual(nonGit["dirs"], want) {
		t.Fatalf("nonGit dirs = %v, want %v", nonGit["dirs"], want)
	}

	// 根目录字段
	if out["root"] != root {
		t.Fatalf("root = %v, want %v", out["root"], root)
	}
}

// 空组也必须出现且计数为 0（--json 同构于"空组显示计数 0"的报告规则）。
func TestRepoCmdJSONEmptyGroups(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.NoRemote("lonely")
	out := runRepoJSON(t, tr.Root)

	for _, key := range []string{"synced", "unpushed", "dirty"} {
		g := group(t, out, key)
		wantInt(t, key+" count", g["count"], 0)
		if repos := reposOf(t, g); len(repos) != 0 {
			t.Fatalf("%s 空组不应包含仓库, 实际 %v", key, repos)
		}
	}
	wantInt(t, "no-remote count", group(t, out, "no-remote")["count"], 1)
	wantInt(t, "nonGit count", out["nonGit"].(map[string]any)["count"], 0)
}

// repoNamed 在分组里按 name 找仓库快照，找不到即失败。
func repoNamed(t *testing.T, g map[string]any, name string) map[string]any {
	t.Helper()
	for _, r := range reposOf(t, g) {
		if r["name"] == name {
			return r
		}
	}
	t.Fatalf("分组 %v 缺少仓库 %q", g["key"], name)
	return nil
}

// branchesOf 取仓库快照的分支明细数组。
func branchesOf(t *testing.T, repo map[string]any) []map[string]any {
	t.Helper()
	raw, ok := repo["branches"].([]any)
	if !ok {
		t.Fatalf("仓库 %v 缺少 branches 数组: %#v", repo["name"], repo["branches"])
	}
	branches := make([]map[string]any, 0, len(raw))
	for _, b := range raw {
		m, ok := b.(map[string]any)
		if !ok {
			t.Fatalf("分支明细不是对象: %#v", b)
		}
		branches = append(branches, m)
	}
	return branches
}

// 接缝 A（#13）：推送判定覆盖所有本地分支，输出附分支明细；detached HEAD 双向归档。
func TestRepoCmdJSONBranchScope(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.UnpushedBranches("multi-branch")
	tr.DetachedSynced("detached-ok")
	tr.DetachedUnpushed("detached-local")
	out := runRepoJSON(t, tr.Root)

	// ⚠️未推送：multi-branch 与 detached-local；detached-ok 不在此组
	g := group(t, out, "unpushed")
	wantInt(t, "unpushed count", g["count"], 2)
	multi := repoNamed(t, g, "multi-branch")
	if multi["branch"] != "main" {
		t.Fatalf("multi-branch 当前分支 = %v, want main", multi["branch"])
	}

	// 分支明细：main 有 upstream 领先 0；两条功能分支无 upstream
	branches := branchesOf(t, multi)
	if len(branches) != 3 {
		t.Fatalf("multi-branch 分支明细数 = %d, want 3: %v", len(branches), branches)
	}
	byName := map[string]map[string]any{}
	for _, b := range branches {
		byName[b["name"].(string)] = b
	}
	if b := byName["main"]; b["hasUpstream"] != true {
		t.Fatalf("main hasUpstream = %v, want true", b["hasUpstream"])
	} else if n, ok := b["ahead"].(float64); !ok || int(n) != 0 {
		t.Fatalf("main ahead = %v, want 0", b["ahead"])
	}
	for _, feat := range []string{"feat-new", "feat-empty"} {
		if b := byName[feat]; b["hasUpstream"] != false {
			t.Fatalf("%s hasUpstream = %v, want false", feat, b["hasUpstream"])
		}
	}

	// detached-local：未推送仅由 detached 信号触发（分支全部已推送）
	dl := repoNamed(t, g, "detached-local")
	if dl["detached"] != true || dl["detachedPushed"] != false {
		t.Fatalf("detached-local detached/detachedPushed = %v/%v, want true/false",
			dl["detached"], dl["detachedPushed"])
	}
	for _, b := range branchesOf(t, dl) {
		if b["name"] == "main" && (b["hasUpstream"] != true || b["ahead"] != float64(0)) {
			t.Fatalf("detached-local 的 main 分支不应未推送: %v", b)
		}
	}

	// ✅已同步：detached-ok（detach 在已推送提交上不构成未推送）
	g = group(t, out, "synced")
	wantInt(t, "synced count", g["count"], 1)
	ok := repoNamed(t, g, "detached-ok")
	if ok["detached"] != true || ok["detachedPushed"] != true {
		t.Fatalf("detached-ok detached/detachedPushed = %v/%v, want true/true",
			ok["detached"], ok["detachedPushed"])
	}
}

// 接缝 A（#13）：零提交三组合与 stash-only 的完整归档。
func TestRepoCmdJSONEdgeArchive(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.EmptyNoRemote("empty-noremote")
	tr.EmptyRemoteClean("empty-remote")
	tr.EmptyRemoteDirty("empty-dirty")
	tr.StashOnly("stash-only")
	out := runRepoJSON(t, tr.Root)

	// 🚨无远程：零提交×无远程（严重度优先于工作区状态）
	g := group(t, out, "no-remote")
	wantInt(t, "no-remote count", g["count"], 1)
	if s := repoNamed(t, g, "empty-noremote"); s["zeroCommits"] != true {
		t.Fatalf("empty-noremote zeroCommits = %v, want true", s["zeroCommits"])
	}

	// ✅已同步：零提交×有远程×工作区干净（无推送判定，无本地独有内容）
	g = group(t, out, "synced")
	wantInt(t, "synced count", g["count"], 1)
	s := repoNamed(t, g, "empty-remote")
	if s["zeroCommits"] != true {
		t.Fatalf("empty-remote zeroCommits = %v, want true", s["zeroCommits"])
	}
	if s["branch"] != "main" {
		t.Fatalf("empty-remote branch = %v, want main（unborn 分支名）", s["branch"])
	}

	// 📝未提交变更：零提交×有远程×工作区有文件；stash-only
	g = group(t, out, "dirty")
	wantInt(t, "dirty count", g["count"], 2)
	s = repoNamed(t, g, "empty-dirty")
	wantInt(t, "empty-dirty untracked", s["untracked"], 2)
	s = repoNamed(t, g, "stash-only")
	wantInt(t, "stash-only stash", s["stash"], 1)
	wantInt(t, "stash-only untracked", s["untracked"], 0)
	wantInt(t, "stash-only modified", s["modified"], 0)

	// ⚠️未推送为空：零提交与 stash-only 都不触发推送判定
	wantInt(t, "unpushed count", group(t, out, "unpushed")["count"], 0)
}

// 接缝 A（#13）：bare 仓库跳过并单独计数，不计入任何分组也不算非 git 目录。
func TestRepoCmdJSONBareSkipped(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.NoRemote("normal")
	tr.Bare("mirror.git")
	tr.NonGitDir("notes")
	out := runRepoJSON(t, tr.Root)

	wantInt(t, "bare", out["bare"], 1)
	wantInt(t, "no-remote count", group(t, out, "no-remote")["count"], 1)
	if s := repoNamed(t, group(t, out, "no-remote"), "normal"); s["name"] != "normal" {
		t.Fatalf("normal 不应受 bare 影响: %v", s)
	}

	nonGit := out["nonGit"].(map[string]any)
	wantInt(t, "nonGit count", nonGit["count"], 1)
	if dirs, ok := nonGit["dirs"].([]any); !ok || len(dirs) != 1 || dirs[0] != "notes" {
		t.Fatalf("nonGit dirs = %v, want 仅 [notes]（bare 不算非 git 目录）", nonGit["dirs"])
	}
}

// containersOf 取"📦 容器汇总"数组。
func containersOf(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	raw, ok := out["containers"].([]any)
	if !ok {
		t.Fatalf("输出缺少 containers 数组: %#v", out["containers"])
	}
	conts := make([]map[string]any, 0, len(raw))
	for _, c := range raw {
		m, ok := c.(map[string]any)
		if !ok {
			t.Fatalf("容器汇总不是对象: %#v", c)
		}
		conts = append(conts, m)
	}
	return conts
}

// 接缝 A（容器下钻）：两层结构产出"📦 容器汇总"节（容器/子仓库数/无远程/未推提交/脏文件）；
// 容器内红牌子仓库以 容器/仓库 前缀进对应分类节；已同步子仓库只在容器汇总计数不逐条列出。
func TestRepoCmdContainerDrilldown(t *testing.T) {
	root := fixture.ContainerTree(t)
	out := runRepoJSON(t, root)

	// 📦容器汇总：唯一容器 xcx，子仓库 4、无远程 1、未推提交 1、脏文件 3
	conts := containersOf(t, out)
	if len(conts) != 1 {
		t.Fatalf("容器数 = %d, want 1: %v", len(conts), conts)
	}
	c := conts[0]
	if c["name"] != "xcx" {
		t.Fatalf("容器 name = %v, want xcx", c["name"])
	}
	wantInt(t, "container repos", c["repos"], 4)
	wantInt(t, "container noRemote", c["noRemote"], 1)
	wantInt(t, "container unpushedCommits", c["unpushedCommits"], 1)
	wantInt(t, "container dirtyFiles", c["dirtyFiles"], 3)

	// ✅已同步：仅顶层 top-synced；容器内已同步子仓库不逐条出现
	g := group(t, out, "synced")
	wantInt(t, "synced count", g["count"], 1)
	repos := reposOf(t, g)
	if len(repos) != 1 || repos[0]["name"] != "top-synced" {
		t.Fatalf("synced 条目 = %v, want 仅 top-synced", repos)
	}

	// 🚨无远程：子仓库带容器前缀
	g = group(t, out, "no-remote")
	wantInt(t, "no-remote count", g["count"], 1)
	if s := reposOf(t, g)[0]; s["name"] != "xcx/app-local" {
		t.Fatalf("no-remote 条目 name = %v, want xcx/app-local", s["name"])
	}

	// ⚠️未推送：子仓库领先 1
	g = group(t, out, "unpushed")
	wantInt(t, "unpushed count", g["count"], 1)
	s := reposOf(t, g)[0]
	if s["name"] != "xcx/app-ahead" {
		t.Fatalf("unpushed 条目 name = %v, want xcx/app-ahead", s["name"])
	}
	wantInt(t, "unpushed ahead", s["ahead"], 1)

	// 📝未提交变更：子仓库 staged/modified/untracked 各 1
	g = group(t, out, "dirty")
	wantInt(t, "dirty count", g["count"], 1)
	s = reposOf(t, g)[0]
	if s["name"] != "xcx/app-dirty" {
		t.Fatalf("dirty 条目 name = %v, want xcx/app-dirty", s["name"])
	}
	wantInt(t, "dirty staged", s["staged"], 1)
	wantInt(t, "dirty modified", s["modified"], 1)
	wantInt(t, "dirty untracked", s["untracked"], 1)

	// 📌非git目录：容器 xcx 归容器汇总，不再按非 git 目录计
	nonGit, ok := out["nonGit"].(map[string]any)
	if !ok {
		t.Fatalf("输出缺少 nonGit: %#v", out["nonGit"])
	}
	wantInt(t, "nonGit count", nonGit["count"], 1)
	if want := []any{"notes"}; !reflect.DeepEqual(nonGit["dirs"], want) {
		t.Fatalf("nonGit dirs = %v, want %v", nonGit["dirs"], want)
	}
}

// 接缝 A（--depth 1）：等同仅扫一级——容器不下钻，按普通非 git 目录计入。
func TestRepoCmdDepthOne(t *testing.T) {
	root := fixture.ContainerTree(t)
	out := runRepoJSON(t, root, "--depth", "1")

	if conts := containersOf(t, out); len(conts) != 0 {
		t.Fatalf("--depth 1 不应发现容器, 实际 %v", conts)
	}
	for _, key := range []string{"synced", "unpushed", "dirty", "no-remote"} {
		want := 0
		if key == "synced" {
			want = 1 // 仅顶层 top-synced，容器子仓库一律不可见
		}
		wantInt(t, key+" count", group(t, out, key)["count"], want)
	}
	if repos := reposOf(t, group(t, out, "synced")); len(repos) != 1 || repos[0]["name"] != "top-synced" {
		t.Fatalf("synced 条目 = %v, want 仅 top-synced", repos)
	}
	// 未下钻的容器与普通目录一并计入非 git 目录
	nonGit, ok := out["nonGit"].(map[string]any)
	if !ok {
		t.Fatalf("输出缺少 nonGit: %#v", out["nonGit"])
	}
	wantInt(t, "nonGit count", nonGit["count"], 2)
	if want := []any{"notes", "xcx"}; !reflect.DeepEqual(nonGit["dirs"], want) {
		t.Fatalf("nonGit dirs = %v, want %v", nonGit["dirs"], want)
	}
}

// 接缝 A（--depth 3）：递归更深层，嵌套仓库各自成条目，容器汇总记在顶层容器；
// 默认深度（2）发现不了三层结构，外层目录按非 git 计。
func TestRepoCmdDepthThree(t *testing.T) {
	root := fixture.NestedTree(t)

	// 默认深度：deep 不可见，outer 无仓库可下钻，按非 git 目录计
	out := runRepoJSON(t, root)
	if conts := containersOf(t, out); len(conts) != 0 {
		t.Fatalf("默认深度不应发现容器, 实际 %v", conts)
	}
	wantInt(t, "no-remote count", group(t, out, "no-remote")["count"], 0)
	nonGit, ok := out["nonGit"].(map[string]any)
	if !ok {
		t.Fatalf("输出缺少 nonGit: %#v", out["nonGit"])
	}
	if want := []any{"notes", "outer"}; !reflect.DeepEqual(nonGit["dirs"], want) {
		t.Fatalf("默认深度 nonGit dirs = %v, want %v", nonGit["dirs"], want)
	}

	// --depth 3：deep 以 outer/mid/deep 进无远程节；outer 成容器，不再计入非 git 目录
	out = runRepoJSON(t, root, "--depth", "3")
	g := group(t, out, "no-remote")
	wantInt(t, "no-remote count", g["count"], 1)
	if s := reposOf(t, g)[0]; s["name"] != "outer/mid/deep" {
		t.Fatalf("no-remote 条目 name = %v, want outer/mid/deep", s["name"])
	}
	conts := containersOf(t, out)
	if len(conts) != 1 {
		t.Fatalf("容器数 = %d, want 1: %v", len(conts), conts)
	}
	c := conts[0]
	if c["name"] != "outer" {
		t.Fatalf("容器 name = %v, want outer（汇总记在顶层容器）", c["name"])
	}
	wantInt(t, "container repos", c["repos"], 1)
	wantInt(t, "container noRemote", c["noRemote"], 1)
	nonGit, ok = out["nonGit"].(map[string]any)
	if !ok {
		t.Fatalf("输出缺少 nonGit: %#v", out["nonGit"])
	}
	if want := []any{"notes"}; !reflect.DeepEqual(nonGit["dirs"], want) {
		t.Fatalf("--depth 3 nonGit dirs = %v, want %v", nonGit["dirs"], want)
	}
}

// 接缝 A（bare 判定下沉）：容器下钻路径同样识别 bare 仓库——计入 bare 计数、
// 不下钻、不产生仓库条目、不算非 git，与顶层口径一致；容器内其余子仓库照常采集。
func TestRepoCmdBareInsideContainer(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("proj")
	tr.CleanSynced("proj/app")
	tr.Bare("proj/mirror.git") // 容器内的 bare：此前既不计数还被无谓下钻
	tr.Bare("top.git")         // 顶层 bare：口径对照
	out := runRepoJSON(t, tr.Root)

	wantInt(t, "bare", out["bare"], 2) // 顶层 + 容器内各一个
	conts := containersOf(t, out)
	if len(conts) != 1 || conts[0]["name"] != "proj" {
		t.Fatalf("容器汇总 = %v, want 仅 proj", conts)
	}
	wantInt(t, "container repos", conts[0]["repos"], 1) // bare 不产生子仓库条目
	for _, key := range []string{"synced", "unpushed", "dirty", "no-remote"} {
		for _, r := range reposOf(t, group(t, out, key)) {
			if strings.Contains(r["name"].(string), "mirror") {
				t.Fatalf("bare 仓库不应出现在分组 %q: %v", key, r)
			}
		}
	}
	nonGit := out["nonGit"].(map[string]any)
	wantInt(t, "nonGit count", nonGit["count"], 0)
}

// 接缝 A（bare 判定下沉）：子树内只有 bare 仓库的顶层目录不计 nonGit
// （与顶层口径一致：bare 不算非 git；含 git 数据的目录不该被当无 git 内容的垃圾提示删除），
// 成为 0 子仓库容器，大小照常计入总占用。
func TestRepoCmdBareOnlySubtree(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("mirrors")
	tr.Bare("mirrors/x.git")
	out := runRepoJSON(t, tr.Root)

	wantInt(t, "bare", out["bare"], 1)
	nonGit := out["nonGit"].(map[string]any)
	wantInt(t, "nonGit count", nonGit["count"], 0)
	conts := containersOf(t, out)
	if len(conts) != 1 || conts[0]["name"] != "mirrors" {
		t.Fatalf("容器汇总 = %v, want 仅 mirrors（0 子仓库容器）", conts)
	}
	wantInt(t, "container repos", conts[0]["repos"], 0)
	if n := int64(conts[0]["sizeBytes"].(float64)); n <= 0 {
		t.Fatalf("容器 sizeBytes = %v, want > 0（大小计入总占用）", conts[0]["sizeBytes"])
	}
}

// 接缝 A（bare 判定下沉 × --depth）：更深层的 bare 仓库在递归深度内同样计数；
// 默认深度看不到的层级维持原口径（按非 git 目录计）。
func TestRepoCmdBareAtDepth(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("outer/mid")
	tr.Bare("outer/mid/mirror.git")

	// 默认深度（2）：mid 不下钻，outer 子树内既无仓库也无 bare → 非 git 目录
	out := runRepoJSON(t, tr.Root)
	wantInt(t, "bare", out["bare"], 0)
	if dirs, ok := out["nonGit"].(map[string]any)["dirs"].([]any); !ok || len(dirs) != 1 || dirs[0] != "outer" {
		t.Fatalf("默认深度 nonGit dirs = %v, want [outer]", out["nonGit"])
	}

	// --depth 3：mirror.git 被识别为 bare 并计数，outer 不再计入非 git
	out = runRepoJSON(t, tr.Root, "--depth", "3")
	wantInt(t, "bare", out["bare"], 1)
	nonGit := out["nonGit"].(map[string]any)
	wantInt(t, "nonGit count", nonGit["count"], 0)
}

// brokenOf 取"破损仓库"汇总块。
func brokenOf(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	b, ok := out["broken"].(map[string]any)
	if !ok {
		t.Fatalf("输出缺少 broken 块: %#v", out["broken"])
	}
	return b
}

// brokenReposOf 取破损仓库明细数组。
func brokenReposOf(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	raw, ok := brokenOf(t, out)["repos"].([]any)
	if !ok {
		t.Fatalf("broken 缺少 repos 数组: %#v", brokenOf(t, out)["repos"])
	}
	repos := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		m, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("破损仓库明细不是对象: %#v", r)
		}
		repos = append(repos, m)
	}
	return repos
}

// 接缝 A（破损仓库）：单个仓库采集失败不中止扫描——破损仓库单独计数并列出
// 路径与错误，不进四类分组、不计 nonGit/bare；其余仓库照常归类；命令仍成功
// （破损是数据不是工具失败）。
func TestRepoCmdBrokenGitRepo(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.BrokenGit("broken")  // 空 .git 目录：发现认仓库，git 不认，采集必败
	tr.CleanSynced("fine")  // 对照：健康仓库照常归类
	tr.NoRemote("local")
	tr.NonGitDir("notes")
	out := runRepoJSON(t, tr.Root)

	// 破损仓库：计数 1，明细含名字、路径与采集错误
	broken := brokenOf(t, out)
	wantInt(t, "broken count", broken["count"], 1)
	entries := brokenReposOf(t, out)
	if len(entries) != 1 {
		t.Fatalf("broken repos 数量 = %d, want 1: %v", len(entries), entries)
	}
	e := entries[0]
	if e["name"] != "broken" {
		t.Fatalf("broken name = %v, want broken", e["name"])
	}
	if want := filepath.Join(tr.Root, "broken"); e["path"] != want {
		t.Fatalf("broken path = %v, want %v", e["path"], want)
	}
	if msg, ok := e["error"].(string); !ok || !strings.Contains(msg, "git remote") {
		t.Fatalf("broken error = %v, want 含采集错误（git remote 失败）", e["error"])
	}

	// 四类分组不受影响：fine 已同步、local 无远程，破损仓库不出现在任何分组
	wantInt(t, "synced count", group(t, out, "synced")["count"], 1)
	if s := findRepo(t, out, "synced", "fine"); s["name"] != "fine" {
		t.Fatalf("fine 应照常归已同步: %v", s)
	}
	wantInt(t, "no-remote count", group(t, out, "no-remote")["count"], 1)
	wantInt(t, "unpushed count", group(t, out, "unpushed")["count"], 0)
	wantInt(t, "dirty count", group(t, out, "dirty")["count"], 0)
	for _, key := range []string{"synced", "unpushed", "dirty", "no-remote"} {
		for _, r := range reposOf(t, group(t, out, key)) {
			if r["name"] == "broken" {
				t.Fatalf("破损仓库不应进入分组 %q", key)
			}
		}
	}

	// 破损 ≠ 非git ≠ bare：nonGit 仅 notes，bare 为 0
	nonGit := out["nonGit"].(map[string]any)
	wantInt(t, "nonGit count", nonGit["count"], 1)
	if want := []any{"notes"}; !reflect.DeepEqual(nonGit["dirs"], want) {
		t.Fatalf("nonGit dirs = %v, want %v", nonGit["dirs"], want)
	}
	wantInt(t, "bare", out["bare"], 0)

	// 口径：仓库总数含破损（顶层条目，大小计入总占用）；可释放仅健康已同步仓库
	sum := summaryOf(t, out)
	wantInt(t, "summary repos", sum["repos"], 3)
	wantInt64(t, "summary freeableBytes（破损不计入可释放）",
		sum["freeableBytes"], int64(findRepo(t, out, "synced", "fine")["sizeBytes"].(float64)))
}

// 接缝 A（破损仓库 × 容器下钻）：容器内破损子仓库同样单独计数（名字带容器前缀），
// 不进容器聚合的红牌口径（无远程/未推提交/脏文件）也不进四类分组；
// 容器内健康子仓库照常归类，扫描不中止。
func TestRepoCmdBrokenInsideContainer(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("xcx")
	tr.BrokenGit("xcx/app-broken")   // 容器内破损：此前会中止整场扫描
	tr.Unpushed("xcx/app-ahead")     // 红牌子仓库对照：照常进未推送节
	tr.CleanSynced("xcx/app-clean")  // 已同步子仓库对照：照常被抑制仅计数
	tr.CleanSynced("top-synced")
	out := runRepoJSON(t, tr.Root)

	// 破损子仓库以 容器/ 前缀进破损汇总
	broken := brokenOf(t, out)
	wantInt(t, "broken count", broken["count"], 1)
	entries := brokenReposOf(t, out)
	if len(entries) != 1 || entries[0]["name"] != "xcx/app-broken" {
		t.Fatalf("broken 明细 = %v, want 仅 xcx/app-broken", entries)
	}

	// 容器聚合：repos 含破损子仓库，但红牌口径不含（破损 ≠ 无远程 ≠ 未推送 ≠ 脏）
	conts := containersOf(t, out)
	if len(conts) != 1 || conts[0]["name"] != "xcx" {
		t.Fatalf("容器汇总 = %v, want 仅 xcx", conts)
	}
	c := conts[0]
	wantInt(t, "container repos", c["repos"], 3)
	wantInt(t, "container noRemote", c["noRemote"], 0)
	wantInt(t, "container unpushedCommits", c["unpushedCommits"], 1) // 仅 app-ahead
	wantInt(t, "container dirtyFiles", c["dirtyFiles"], 0)

	// 四类分组：app-ahead 进未推送；app-clean 抑制；破损不出现在任何分组
	g := group(t, out, "unpushed")
	wantInt(t, "unpushed count", g["count"], 1)
	if s := reposOf(t, g)[0]; s["name"] != "xcx/app-ahead" {
		t.Fatalf("unpushed 条目 = %v, want xcx/app-ahead", s)
	}
	wantInt(t, "synced count", group(t, out, "synced")["count"], 1) // 仅 top-synced
	wantInt(t, "no-remote count", group(t, out, "no-remote")["count"], 0)
	wantInt(t, "dirty count", group(t, out, "dirty")["count"], 0)

	// 破损子仓库不改变顶层口径：xcx 仍是容器，不算非 git
	nonGit := out["nonGit"].(map[string]any)
	wantInt(t, "nonGit count", nonGit["count"], 0)
}


// findRepo 在整份输出里按分组与名字找仓库快照，找不到即失败。
func findRepo(t *testing.T, out map[string]any, groupKey, name string) map[string]any {
	t.Helper()
	for _, r := range reposOf(t, group(t, out, groupKey)) {
		if r["name"] == name {
			return r
		}
	}
	t.Fatalf("分组 %q 中找不到仓库 %q", groupKey, name)
	return nil
}

// 接缝 A（--fetch 失败路径）：不可达远程的仓库打 fetchFailed 标记（⚠ 远程未验证），
// 归类仍按本地数据；单仓库 fetch 失败不阻塞其余仓库的扫描与归类。
func TestRepoCmdFetchUnreachableRemote(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.UnreachableRemote("broken-remote") // 远程不可达，本地判定已同步
	tr.CleanSynced("fine")                // 远程可达（本地裸仓）
	tr.NoRemote("offline")                // 无远程：fetch --all 空操作，不该有标记

	out := runRepoJSON(t, tr.Root, "--fetch")

	// broken-remote：fetch 失败 → ⚠ 远程未验证，但归类不变（本地缓存仍显示已同步）
	broken := findRepo(t, out, "synced", "broken-remote")
	if broken["fetchFailed"] != true {
		t.Fatalf("broken-remote fetchFailed = %v, want true（⚠ 远程未验证）", broken["fetchFailed"])
	}

	// fine：可达远程照常归类，无标记；证明失败仓库没有阻塞整体扫描
	fine := findRepo(t, out, "synced", "fine")
	if fine["fetchFailed"] != false {
		t.Fatalf("fine fetchFailed = %v, want false", fine["fetchFailed"])
	}

	// offline：无远程仓库 fetch 为空操作，不误打标记
	offline := findRepo(t, out, "no-remote", "offline")
	if offline["fetchFailed"] != false {
		t.Fatalf("offline fetchFailed = %v, want false（无远程不该打 ⚠）", offline["fetchFailed"])
	}
}

// 接缝 A（--fetch 成功路径，本地裸 origin 离线可达）：fetch --prune 刷新远程跟踪引用后，
// 远程已消失的 main 被修剪（upstream gone），判定从未推送前缓存里的"已同步"变为"未推送"。
// 若 fetch 未真正执行、或在本地判定之后才执行，本测试失败。
func TestRepoCmdFetchRefreshesTracking(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.RemoteBranchDeleted("stale-cache") // 远程 main 已删，本地缓存未刷新

	out := runRepoJSON(t, tr.Root, "--fetch")

	s := findRepo(t, out, "unpushed", "stale-cache")
	if s["fetchFailed"] != false {
		t.Fatalf("stale-cache fetchFailed = %v, want false（origin 可达，fetch 应成功）", s["fetchFailed"])
	}
	if s["hasUpstream"] != false {
		t.Fatalf("stale-cache hasUpstream = %v, want false（fetch --prune 修剪后 upstream gone）", s["hasUpstream"])
	}
}

// 接缝 A（--fetch × 容器下钻）：容器子仓库同样被 fetch 刷新——远程 main 已删的
// 子仓库经 --fetch --prune 后从未推送前缓存的"已同步（不逐条列出）"变为"未推送"，
// 以 xcx/ 前缀出现在未推送节。若 fetch 漏掉容器子仓库，其缓存不刷新，本测试失败。
func TestRepoCmdFetchInsideContainer(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("xcx")
	tr.RemoteBranchDeleted("xcx/stale-sub")

	out := runRepoJSON(t, tr.Root, "--fetch")

	s := findRepo(t, out, "unpushed", "xcx/stale-sub")
	if s["hasUpstream"] != false {
		t.Fatalf("xcx/stale-sub hasUpstream = %v, want false（fetch --prune 修剪后 upstream gone）", s["hasUpstream"])
	}
	if s["fetchFailed"] != false {
		t.Fatalf("xcx/stale-sub fetchFailed = %v, want false（本地裸 origin 可达）", s["fetchFailed"])
	}

	// 容器汇总照常聚合该子仓库
	conts := containersOf(t, out)
	if len(conts) != 1 || conts[0]["name"] != "xcx" {
		t.Fatalf("容器汇总 = %v, want 仅 xcx", conts)
	}
	wantInt(t, "container repos", conts[0]["repos"], 1)
}

// 接缝 A（默认模式零网络）：远程 main 已删的仓库在不带 --fetch 时判定不变（已同步）。
// 任何 git fetch --prune 都会修剪过期的 remote-tracking 引用使判定变为未推送；
// 判定维持"已同步"即证明默认模式没有执行任何 fetch（零网络调用）。
func TestRepoCmdDefaultModeNoFetch(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.RemoteBranchDeleted("stale-cache") // fetch 探针：若被 fetch 判定会变未推送
	tr.UnreachableRemote("broken-remote") // 标记探针：若被 fetch 会带失败标记

	out := runRepoJSON(t, tr.Root)

	// 两个探针仓库都应照常按本地数据归类为已同步，且无 fetch 痕迹
	for _, name := range []string{"stale-cache", "broken-remote"} {
		s := findRepo(t, out, "synced", name)
		if s["fetchFailed"] != false {
			t.Fatalf("%s fetchFailed = %v, want false（默认模式不该 fetch）", name, s["fetchFailed"])
		}
	}
}

// 接缝 A（#15）：每行仓库快照含 大小/提交数/最后活动。
// 提交数取 HEAD 可达提交数；最后活动取 HEAD 的 committer 时间（RFC3339）；
// 零提交仓库提交数为 0、最后活动为空；大小为整个目录（含 .git）的字节数。
func TestRepoCmdJSONRepoMetrics(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.CleanSynced("synced-1")
	tr.UnpushedN("many-commits", 4) // 1 个已推 + 4 个本地 = 5 个提交
	tr.CommitDate = "2020-05-01T12:00:00+08:00" // 跨年提交：最后活动停在 2020
	tr.NoRemote("old-repo")
	tr.CommitDate = ""
	tr.EmptyRemoteClean("empty") // 零提交：无最后活动

	out := runRepoJSON(t, tr.Root)

	s := findRepo(t, out, "synced", "synced-1")
	wantInt(t, "synced-1 commitCount", s["commitCount"], 1)
	thisYear := strconv.Itoa(time.Now().Year()) + "-"
	if act, ok := s["lastActivity"].(string); !ok || !strings.HasPrefix(act, thisYear) {
		t.Fatalf("synced-1 lastActivity = %v, want 当年（%s）开头的 RFC3339", s["lastActivity"], thisYear)
	}
	if n, ok := s["sizeBytes"].(float64); !ok || n <= 0 {
		t.Fatalf("synced-1 sizeBytes = %v, want > 0（含 .git）", s["sizeBytes"])
	}

	m := findRepo(t, out, "unpushed", "many-commits")
	wantInt(t, "many-commits commitCount", m["commitCount"], 5)

	o := findRepo(t, out, "no-remote", "old-repo")
	if act, ok := o["lastActivity"].(string); !ok || !strings.HasPrefix(act, "2020-05-01") {
		t.Fatalf("old-repo lastActivity = %v, want 2020-05-01 开头（跨年提交时间保留）", o["lastActivity"])
	}

	e := findRepo(t, out, "synced", "empty")
	wantInt(t, "empty commitCount", e["commitCount"], 0)
	if e["lastActivity"] != "" {
		t.Fatalf("empty lastActivity = %v, want 空串（零提交无活动）", e["lastActivity"])
	}
}

// 接缝 A（spec 故事 24）：behind 落后数——%(upstream:track) 的 behind 值被解析并
// 在仓库与分支层输出（JSON 同构字段）；落后不影响归类（已推送且干净仍归已同步）。
func TestRepoCmdBehindCount(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Behind("lagging", 2)   // main 落后 2：已同步组，仅多一个落后标记
	tr.CleanSynced("current") // 落后 0
	out := runRepoJSON(t, tr.Root)

	// lagging：仓库层 behind=2；分支层 main behind=2、ahead=0
	lag := findRepo(t, out, "synced", "lagging")
	wantInt(t, "lagging behind", lag["behind"], 2)
	for _, b := range branchesOf(t, lag) {
		if b["name"] == "main" {
			wantInt(t, "lagging main behind", b["behind"], 2)
			wantInt(t, "lagging main ahead", b["ahead"], 0)
		}
	}

	// current：behind=0（字段存在且为零）
	cur := findRepo(t, out, "synced", "current")
	wantInt(t, "current behind", cur["behind"], 0)
}

// 接缝 A（spec 故事 24）：behind 累计口径——仓库层 behind 为各有 upstream 分支的
// 落后数之和（main 落后 1 + feat 落后 1 = 2）。
func TestRepoCmdBehindAccumulates(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.BehindBranches("multi-lag")
	out := runRepoJSON(t, tr.Root)

	s := findRepo(t, out, "synced", "multi-lag")
	wantInt(t, "multi-lag behind", s["behind"], 2)
	byName := map[string]map[string]any{}
	for _, b := range branchesOf(t, s) {
		byName[b["name"].(string)] = b
	}
	for _, name := range []string{"main", "feat"} {
		wantInt(t, "multi-lag "+name+" behind", byName[name]["behind"], 1)
	}
}

// summaryOf 取顶部汇总块。
func summaryOf(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	s, ok := out["summary"].(map[string]any)
	if !ok {
		t.Fatalf("输出缺少 summary 块: %#v", out["summary"])
	}
	return s
}

// 接缝 A（#15）：顶部汇总——仓库总数（一级+容器内）、总占用（顶层条目合计，
// 每个顶层条目只算一次防容器双计）、可释放空间（已同步组合计）。
// 总占用做精确核算：顶层仓库 sizeBytes + 容器整体 sizeBytes + 非 git 目录字节数
// （fixture 的 notes/note.txt 内容字节数确定），若容器子仓库被双计则等式必不成立。
func TestRepoCmdJSONSummary(t *testing.T) {
	root := fixture.ContainerTree(t)
	out := runRepoJSON(t, root)

	sum := summaryOf(t, out)
	wantInt(t, "summary repos", sum["repos"], 5)        // top-synced + 容器 4 子仓库
	wantInt(t, "summary subRepos", sum["subRepos"], 4)
	wantInt(t, "summary containers", sum["containers"], 1)
	wantInt(t, "summary nonGitDirs", sum["nonGitDirs"], 1)

	// 顶层条目精确核算：top-synced + xcx 整体 + notes
	topSize := int64(findRepo(t, out, "synced", "top-synced")["sizeBytes"].(float64))
	conts := containersOf(t, out)
	if contSize := int64(conts[0]["sizeBytes"].(float64)); contSize <= 0 {
		t.Fatalf("容器 sizeBytes = %v, want > 0", conts[0]["sizeBytes"])
	} else {
		wantTotal := topSize + contSize + int64(len("不是仓库\n"))
		wantInt64(t, "summary totalBytes（顶层条目合计，容器子仓库不双计）",
			sum["totalBytes"], wantTotal)
	}

	// 可释放空间 = 已同步仓库合计，不限层级（GLOSSARY）：顶层已同步组 + 容器内
	// 被抑制不逐条列出的已同步子仓库（xcx/app-clean），容器汇总给出已同步大小。
	topSynced := int64(findRepo(t, out, "synced", "top-synced")["sizeBytes"].(float64))
	syncedInContainer := int64(conts[0]["syncedBytes"].(float64))
	if syncedInContainer <= 0 {
		t.Fatalf("容器 syncedBytes = %v, want > 0（app-clean 已同步）", conts[0]["syncedBytes"])
	}
	wantInt64(t, "summary freeableBytes（已同步仓库合计，不限层级）",
		sum["freeableBytes"], topSynced+syncedInContainer)
}

// 接缝 A（可释放空间口径）：FreeableBytes 含容器内被抑制的已同步子仓库——
// 精确等式 freeable = 顶层已同步组大小合计 + 各容器已同步大小合计；红牌子子仓库不参与。
func TestRepoCmdFreeableIncludesContainerSynced(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("a")
	tr.CleanSynced("a/sync-1")
	tr.CleanSynced("a/sync-2")
	tr.Dirty("a/dirty-1") // 红牌子子仓库：计入容器脏文件，不计入已同步大小
	tr.Container("b")
	tr.CleanSynced("b/sync-3")
	tr.CleanSynced("top-synced")
	out := runRepoJSON(t, tr.Root)

	// 顶层已同步组仅 top-synced（容器内已同步子仓库被抑制不逐条列出）
	g := group(t, out, "synced")
	wantInt(t, "synced count", g["count"], 1)
	want := int64(findRepo(t, out, "synced", "top-synced")["sizeBytes"].(float64))

	conts := containersOf(t, out)
	if len(conts) != 2 {
		t.Fatalf("容器数 = %d, want 2: %v", len(conts), conts)
	}
	for _, c := range conts {
		n := int64(c["syncedBytes"].(float64))
		if n <= 0 {
			t.Fatalf("容器 %v syncedBytes = %v, want > 0", c["name"], c["syncedBytes"])
		}
		if n > int64(c["sizeBytes"].(float64)) {
			t.Fatalf("容器 %v syncedBytes %d 超过容器总大小 %d", c["name"], n, c["sizeBytes"])
		}
		want += n
	}
	sum := summaryOf(t, out)
	wantInt64(t, "summary freeableBytes（顶层组 + 各容器已同步大小）", sum["freeableBytes"], want)
}

// wantInt64 是 wantInt 的 int64 版（大小字节数超出 float64 精度前足够用）。
func wantInt64(t *testing.T, ctx string, got any, want int64) {
	t.Helper()
	n, ok := got.(float64)
	if !ok || int64(n) != want {
		t.Fatalf("%s = %v, want %d", ctx, got, want)
	}
}

// orderOf 提取分组下仓库快照的 name 序列（断言排序用）。
func orderOf(t *testing.T, g map[string]any) []string {
	t.Helper()
	names := make([]string, 0, 4)
	for _, r := range reposOf(t, g) {
		names = append(names, r["name"].(string))
	}
	return names
}

// 接缝 A（#15）：各组默认排序——已同步按大小降序、未推送按未推提交数降序、
// 未提交变更按脏文件数降序、无远程按最后活动时间降序（新→旧）。
// 仓库命名故意与期望顺序相反：若实现退化为按名排序，本测试失败。
func TestRepoCmdSortDefaults(t *testing.T) {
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

	out := runRepoJSON(t, tr.Root)

	if got := orderOf(t, group(t, out, "synced")); !reflect.DeepEqual(got, []string{"zz-big", "aa-small"}) {
		t.Fatalf("synced 默认按大小降序 = %v", got)
	}
	if got := orderOf(t, group(t, out, "unpushed")); !reflect.DeepEqual(got, []string{"zz-ahead3", "aa-ahead1"}) {
		t.Fatalf("unpushed 默认按未推提交数降序 = %v", got)
	}
	if got := orderOf(t, group(t, out, "dirty")); !reflect.DeepEqual(got, []string{"zz-dirty5", "aa-dirty2"}) {
		t.Fatalf("dirty 默认按脏文件数降序 = %v", got)
	}
	if got := orderOf(t, group(t, out, "no-remote")); !reflect.DeepEqual(got, []string{"zz-new", "aa-old"}) {
		t.Fatalf("no-remote 默认按最后活动降序 = %v", got)
	}
}

// 接缝 A（可释放空间口径）：可释放建议按 freeable>0 触发——容器内有已同步子仓库
// 而顶层已同步组为空时同样提示（可释放口径不限层级）。
func TestRepoCmdAdviceFreeableInsideContainer(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("xcx")
	tr.CleanSynced("xcx/sub-synced")
	out := runRepoJSON(t, tr.Root)

	wantInt(t, "synced count", group(t, out, "synced")["count"], 0) // 顶层已同步组为空
	raw, ok := out["advice"].([]any)
	if !ok {
		t.Fatalf("输出缺少 advice 数组: %#v", out["advice"])
	}
	joined := ""
	for _, a := range raw {
		s, ok := a.(string)
		if !ok {
			t.Fatalf("advice 条目不是字符串: %#v", a)
		}
		joined += s + "\n"
	}
	if !strings.Contains(joined, "已同步仓库可释放") {
		t.Fatalf("advice 缺少可释放提示（容器内已同步也应触发）:\n%s", joined)
	}
}

// runRepoExpectError 执行预期失败的 `dev repo --json [flags] <target>`，返回错误信息。
func runRepoExpectError(t *testing.T, target string, flags ...string) error {
	t.Helper()
	if repoCmd, _, err := rootCmd.Find([]string{"repo"}); err == nil {
		repoCmd.Flags().VisitAll(func(f *pflag.Flag) {
			_ = f.Value.Set(f.DefValue)
		})
	}
	args := append([]string{"repo", "--json"}, flags...)
	args = append(args, target)
	var buf bytes.Buffer
	rootCmd.SetArgs(args)
	rootCmd.SetOut(&buf)
	rootCmd.SetErr(&buf)
	t.Cleanup(func() {
		rootCmd.SetArgs(nil)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	})
	err := rootCmd.Execute()
	if err == nil {
		t.Fatalf("dev repo %v 应失败，实际成功:\n%s", args, buf.String())
	}
	return err
}

// 接缝 A（#15）：--sort=size|time|commits 统一覆盖各组默认排序（含已同步组），
// 报告记录生效键；非法取值报错而非静默忽略。
func TestRepoCmdSortOverride(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.CommitDate = "2021-03-04T10:00:00+08:00"
	tr.SyncedSized("zz-big", 2<<20, 1) // 大、旧、1 提交
	tr.CommitDate = ""
	tr.SyncedSized("aa-small", 16<<10, 3) // 小、新、3 提交
	root := tr.Root

	// 默认：按大小 [zz-big, aa-small]，sort 记录 default
	out := runRepoJSON(t, root)
	if got := orderOf(t, group(t, out, "synced")); !reflect.DeepEqual(got, []string{"zz-big", "aa-small"}) {
		t.Fatalf("默认排序 = %v", got)
	}
	if out["sort"] != "default" {
		t.Fatalf("sort = %v, want default", out["sort"])
	}

	// --sort time：统一按最后活动降序 [aa-small(新), zz-big(旧)]
	out = runRepoJSON(t, root, "--sort", "time")
	if got := orderOf(t, group(t, out, "synced")); !reflect.DeepEqual(got, []string{"aa-small", "zz-big"}) {
		t.Fatalf("--sort time = %v", got)
	}
	if out["sort"] != "time" {
		t.Fatalf("sort = %v, want time", out["sort"])
	}

	// --sort commits：统一按提交数降序 [aa-small(3), zz-big(1)]
	out = runRepoJSON(t, root, "--sort", "commits")
	if got := orderOf(t, group(t, out, "synced")); !reflect.DeepEqual(got, []string{"aa-small", "zz-big"}) {
		t.Fatalf("--sort commits = %v", got)
	}

	// --sort size：与默认一致的显式覆盖
	out = runRepoJSON(t, root, "--sort", "size")
	if got := orderOf(t, group(t, out, "synced")); !reflect.DeepEqual(got, []string{"zz-big", "aa-small"}) {
		t.Fatalf("--sort size = %v", got)
	}
	if out["sort"] != "size" {
		t.Fatalf("sort = %v, want size", out["sort"])
	}

	// 非法取值：命令报错
	if err := runRepoExpectError(t, root, "--sort", "bogus"); err == nil {
		t.Fatalf("--sort bogus 应报错")
	}
}

// 接缝 A（#15 补齐，spec 故事 16 完整性）：📦容器汇总的"远程未验证"计数覆盖容器内
// fetch 失败的子仓库——包括被抑制不逐条列出的已同步子仓库（其 ⚠ 标记在分组节不可见），
// 与已列出的红牌子仓库。
func TestRepoCmdContainerFetchUnverified(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.Container("xcx")
	tr.UnreachableRemote("xcx/sub-synced") // 已同步：被抑制不逐条列出，⚠ 只能靠容器计数可见
	tr.UnreachableRemoteDirty("xcx/sub-dirty") // 脏：逐条列出且带 ⚠，同时计入容器计数
	tr.CleanSynced("xcx/sub-fine")         // fetch 成功：不计数
	tr.UnreachableRemote("top-broken")     // 顶层仓库：不进容器计数

	out := runRepoJSON(t, tr.Root, "--fetch")

	conts := containersOf(t, out)
	if len(conts) != 1 || conts[0]["name"] != "xcx" {
		t.Fatalf("容器汇总 = %v, want 仅 xcx", conts)
	}
	wantInt(t, "container fetchUnverified", conts[0]["fetchUnverified"], 2)

	// 被抑制的已同步子仓库不出现在分组节（其 ⚠ 由容器计数表达）
	for _, r := range reposOf(t, group(t, out, "synced")) {
		if r["name"] == "xcx/sub-synced" {
			t.Fatalf("xcx/sub-synced 应被抑制不逐条列出: %v", r)
		}
	}
	// 红牌子仓库照常逐条列出且带失败标记
	if s := findRepo(t, out, "dirty", "xcx/sub-dirty"); s["fetchFailed"] != true {
		t.Fatalf("xcx/sub-dirty fetchFailed = %v, want true", s["fetchFailed"])
	}
}

// 接缝 A（#15）：💡 确定性建议——纯规则生成、零主观内容，按严重度排列：
// 无远程计数 / 未推提交最多的容器 / 脏仓库计数 / 已同步可释放空间（--fetch 提醒）；
// 无可建议项时为空数组。
func TestRepoCmdAdvice(t *testing.T) {
	root := fixture.ContainerTree(t) // top-synced + xcx(app-ahead 1 未推 / app-dirty / app-local)
	out := runRepoJSON(t, root)

	raw, ok := out["advice"].([]any)
	if !ok {
		t.Fatalf("输出缺少 advice 数组: %#v", out["advice"])
	}
	joined := ""
	for _, a := range raw {
		s, ok := a.(string)
		if !ok {
			t.Fatalf("advice 条目不是字符串: %#v", a)
		}
		joined += s + "\n"
	}
	for _, want := range []string{
		"无远程仓库 1 个",
		"容器 xcx 有 1 个未推提交，清理前先处理",
		"未提交变更仓库 1 个",
		"已同步仓库可释放",
		"--fetch 验证远程仍在",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("advice 缺少 %q，实际:\n%s", want, joined)
		}
	}

	// 无仓库树：无建议（空数组而非 null）
	tr := fixture.NewTree(t)
	tr.NonGitDir("notes")
	out = runRepoJSON(t, tr.Root)
	if adv, ok := out["advice"].([]any); !ok || len(adv) != 0 {
		t.Fatalf("空树 advice = %#v, want []", out["advice"])
	}
}

// 接缝 A（worktree 去重）：linked worktree 与主仓同场扫描且工作区干净时是重复视图
// （分支与推送状态为主仓共享事实，由主仓行表达）——不进分组不计数，跳过名单单列；
// 脏 worktree 保留并带 isWorktree 标记（删目录即丢其独有的未提交内容）。
func TestRepoCmdWorktreeDedupe(t *testing.T) {
	tr := fixture.NewTree(t)
	main := tr.UnpushedBranches("main-repo") // 未推送主仓：feat-new/feat-empty 无 upstream
	tr.WorktreeOf(main, "wt-dir/w-clean", "ticket/1")
	dirty := tr.WorktreeOf(main, "wt-dir/w-dirty", "ticket/2")
	tr.Write(dirty, "untracked.txt", "脏 worktree\n")
	out := runRepoJSON(t, tr.Root)

	// 跳过名单：只有干净视图
	if wts, ok := out["worktrees"].([]any); !ok || len(wts) != 1 || wts[0] != "wt-dir/w-clean" {
		t.Fatalf("worktrees = %#v, want [wt-dir/w-clean]", out["worktrees"])
	}

	// ⚠️未推送：主仓 + 脏 worktree 各一行，干净视图不重复出现
	g := group(t, out, "unpushed")
	wantInt(t, "unpushed count", g["count"], 2)
	for _, r := range reposOf(t, g) {
		if r["name"] == "wt-dir/w-clean" {
			t.Fatalf("干净 worktree 不应进分组: %#v", r)
		}
	}
	wd := repoNamed(t, g, "wt-dir/w-dirty")
	if wd["isWorktree"] != true {
		t.Fatalf("w-dirty isWorktree = %v, want true: %#v", wd["isWorktree"], wd)
	}
	wantInt(t, "w-dirty untracked", wd["untracked"], 1)

	// 汇总与容器：跳过视图不计仓库数、不虚增容器子仓库数
	if s, ok := out["summary"].(map[string]any); !ok {
		t.Fatalf("输出缺少 summary: %#v", out["summary"])
	} else {
		wantInt(t, "summary repos", s["repos"], 2) // 主仓 + 脏 worktree
	}
	conts, ok := out["containers"].([]any)
	if !ok || len(conts) != 1 {
		t.Fatalf("containers = %#v, want 1 个", out["containers"])
	}
	if c, ok := conts[0].(map[string]any); !ok || c["name"] != "wt-dir" {
		t.Fatalf("container[0] = %#v, want wt-dir", conts[0])
	} else {
		wantInt(t, "wt-dir 子仓库数", c["repos"], 1)
	}
}

// 接缝 A（worktree 去重）：主仓不在扫描范围内时，worktree 是同库在场内的唯一视图，
// 保留不跳过（新建分支无 upstream，归未推送）。
func TestRepoCmdWorktreeOrphanKept(t *testing.T) {
	tr := fixture.NewTree(t)
	// 主仓建在扫描根之外，扫描范围内只有它的 worktree
	mainDir := tr.PushedOutside("solo")
	tr.WorktreeOf(mainDir, "wt-dir/w-solo", "ticket/9")
	out := runRepoJSON(t, tr.Root)

	// 主仓不在场：无跳过，worktree 作为唯一视图保留
	if wts, ok := out["worktrees"].([]any); !ok || len(wts) != 0 {
		t.Fatalf("worktrees = %#v, want []", out["worktrees"])
	}
	g := group(t, out, "unpushed")
	wantInt(t, "unpushed count", g["count"], 1)
	if s := repoNamed(t, g, "wt-dir/w-solo"); s["isWorktree"] != true {
		t.Fatalf("w-solo isWorktree = %v, want true: %#v", s["isWorktree"], s)
	}
}

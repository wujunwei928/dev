package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wujunwei928/dev/internal/repo/fixture"
)

// TestMain 隔离 viper 配置：cobra OnInitialize 会在命令执行时触发 initConfig，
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

// runRepoJSON 执行 `dev repo --json <target>`，返回解码后的整份 JSON。
// 走通用 map 断言线格式（json tag 契约），不复用内部类型避免同义反复。
func runRepoJSON(t *testing.T, target string) map[string]any {
	t.Helper()

	var buf bytes.Buffer
	rootCmd.SetArgs([]string{"repo", "--json", target})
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

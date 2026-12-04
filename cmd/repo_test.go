package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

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

// obj 把 JSON 解码出的值当对象取，类型不符即失败。
func obj(t *testing.T, ctx string, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s 不是 JSON 对象: %#v", ctx, v)
	}
	return m
}

// list 把 JSON 解码出的值当数组取，类型不符（含 null）即失败。
func list(t *testing.T, ctx string, v any) []any {
	t.Helper()
	a, ok := v.([]any)
	if !ok {
		t.Fatalf("%s 不是 JSON 数组: %#v", ctx, v)
	}
	return a
}

// wantKeys 断言 JSON 对象恰好含有这些键。json tag 是 --json 的对外契约（供脚本消费），
// 仓库如何归类、如何计数的行为断言在 internal/repo 的包接口测试里，键集只在这里把守：
// 增删字段都是契约变更，须同步更新本处。
func wantKeys(t *testing.T, ctx string, m map[string]any, want ...string) {
	t.Helper()
	got := make([]string, 0, len(m))
	for k := range m {
		got = append(got, k)
	}
	sort.Strings(got)
	want = append([]string(nil), want...)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s 的键 = %v, want %v", ctx, got, want)
	}
}

// 接缝 A：fixture 仓库树（四种仓库 + 非 git 目录）端到端断言 --json 同构输出。
// 行为断言在 internal/repo 的包接口测试里（TestStatDefaultTree 等）；本文件只把守
// --json 这一种呈现。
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

	// 键集契约：每层的键恰好是这些。
	wantKeys(t, "报告", out,
		"root", "sort", "summary", "groups", "containers", "nonGit", "broken", "bare", "worktrees", "advice")
	wantKeys(t, "summary", obj(t, "summary", out["summary"]),
		"repos", "subRepos", "containers", "nonGitDirs", "totalBytes", "freeableBytes")
	wantKeys(t, "nonGit", nonGit, "count", "dirs")
	wantKeys(t, "broken", obj(t, "broken", out["broken"]), "count", "repos")
	wantKeys(t, "分组", group(t, out, "synced"), "key", "label", "count", "repos")
	snap := reposOf(t, group(t, out, "synced"))[0]
	wantKeys(t, "仓库快照", snap,
		"name", "path", "branch", "isWorktree", "hasRemote", "branches",
		"detached", "detachedPushed", "zeroCommits", "stash",
		"staged", "modified", "untracked", "hasUpstream", "ahead", "behind",
		"commitCount", "lastActivity", "sizeBytes", "fetchFailed")
	wantKeys(t, "分支明细", obj(t, "分支明细", list(t, "branches", snap["branches"])[0]),
		"name", "hasUpstream", "ahead", "behind")

	// 容器行与破损条目要两层结构、破损仓库才出现：换一棵树补齐这两层。
	tr := fixture.NewTree(t)
	tr.Container("xcx")
	tr.CleanSynced("xcx/sub")
	tr.BrokenGit("broken")
	out = runRepoJSON(t, tr.Root)

	wantKeys(t, "容器行", obj(t, "容器行", list(t, "containers", out["containers"])[0]),
		"name", "repos", "noRemote", "unpushedCommits", "dirtyFiles", "fetchUnverified", "syncedBytes", "sizeBytes")
	wantKeys(t, "破损条目",
		obj(t, "破损条目", list(t, "broken.repos", obj(t, "broken", out["broken"])["repos"])[0]),
		"name", "path", "error")
}

// 空组也必须出现且计数为 0（--json 同构于"空组显示计数 0"的报告规则）；
// 完全空的目录下每个清单都是 [] 而非 null（脚本免于判空）。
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

	out = runRepoJSON(t, fixture.NewTree(t).Root)
	for _, key := range []string{"synced", "unpushed", "dirty", "no-remote"} {
		if repos := reposOf(t, group(t, out, key)); len(repos) != 0 {
			t.Fatalf("空目录的 %s 组 = %v, want []", key, repos)
		}
	}
	for _, key := range []string{"containers", "worktrees", "advice"} {
		if got := list(t, key, out[key]); len(got) != 0 {
			t.Fatalf("空目录的 %s = %#v, want []", key, got)
		}
	}
	if got := list(t, "nonGit.dirs", obj(t, "nonGit", out["nonGit"])["dirs"]); len(got) != 0 {
		t.Fatalf("空目录的 nonGit.dirs = %#v, want []", got)
	}
	if got := list(t, "broken.repos", obj(t, "broken", out["broken"])["repos"]); len(got) != 0 {
		t.Fatalf("空目录的 broken.repos = %#v, want []", got)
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

// 接缝 A（flag 用例）：--sort 的非法取值让命令报错，而非静默忽略或照常成功。
// 取值是否合法由 repo.ParseSortKey 判定（包内已有表驱动测试），这里只验证命令层的接线。
func TestRepoCmdSortFlagRejected(t *testing.T) {
	root := fixture.NewTree(t).Root
	err := runRepoExpectError(t, root, "--sort", "bogus")
	if !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("--sort bogus 的错误应指出非法取值，实际: %v", err)
	}
	runRepoJSON(t, root, "--sort", "size") // 同一目录换合法取值即成功：失败只来自 flag
}

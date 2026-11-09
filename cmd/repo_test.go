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

// runRepoJSON 执行 `dev repo --json [extraArgs...] <target>`，返回解码后的整份 JSON。
// 走通用 map 断言线格式（json tag 契约），不复用内部类型避免同义反复。
func runRepoJSON(t *testing.T, target string, extraArgs ...string) map[string]any {
	t.Helper()

	var buf bytes.Buffer
	args := append([]string{"repo", "--json"}, extraArgs...)
	rootCmd.SetArgs(append(args, target))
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

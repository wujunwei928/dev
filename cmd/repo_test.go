package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/spf13/pflag"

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

// findRepo 在指定分组里按名字找仓库快照，找不到即失败。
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

// 接缝 A（默认模式零网络）：远程 main 已删的仓库在不带 --fetch 时判定不变（已同步）。
// 任何 git fetch --prune 都会修剪过期的 remote-tracking 引用使判定变为未推送；
// 判定维持"已同步"即证明默认模式没有执行任何 fetch（零网络调用）。
func TestRepoCmdDefaultModeNoFetch(t *testing.T) {
	tr := fixture.NewTree(t)
	tr.RemoteBranchDeleted("stale-cache")  // fetch 探针：若被 fetch 判定会变未推送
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

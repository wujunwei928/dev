package repo_test

import (
	"testing"

	"github.com/wujunwei928/dev/internal/repo"
)

// 接缝 B：分类纯函数表驱动（GLOSSARY.md 四类互斥归档，最高严重度优先）。
func TestClassify(t *testing.T) {
	tests := []struct {
		name string
		snap repo.Snapshot
		want repo.Category
	}{
		{
			name: "无远程：未配置任何 remote",
			snap: repo.Snapshot{Branch: "main", Staged: 1},
			want: repo.CategoryNoRemote,
		},
		{
			name: "未推送：当前分支领先 upstream",
			snap: repo.Snapshot{HasRemote: true, HasUpstream: true, Ahead: 1},
			want: repo.CategoryUnpushed,
		},
		{
			name: "未提交变更：已推送但工作区有 untracked",
			snap: repo.Snapshot{HasRemote: true, HasUpstream: true, Untracked: 2},
			want: repo.CategoryDirty,
		},
		{
			name: "已同步：已推送且工作区干净",
			snap: repo.Snapshot{HasRemote: true, HasUpstream: true, Ahead: 0},
			want: repo.CategorySynced,
		},
		{
			name: "fetch 失败不改变归类（⚠ 远程未验证 仅是标记，仍按本地数据）",
			snap: repo.Snapshot{HasRemote: true, HasUpstream: true, Ahead: 0, FetchFailed: true},
			want: repo.CategorySynced,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := repo.Classify(tt.snap); got != tt.want {
				t.Fatalf("Classify(%+v) = %v, want %v", tt.snap, got, tt.want)
			}
		})
	}
}

// 严重度互斥归档与 dirty 口径细分：staged/modified/untracked 任一非空即脏。
func TestClassifyPrecedenceAndDirty(t *testing.T) {
	tests := []struct {
		name string
		snap repo.Snapshot
		want repo.Category
	}{
		{
			name: "无远程优先于未提交变更",
			snap: repo.Snapshot{Staged: 1, Modified: 1, Untracked: 1},
			want: repo.CategoryNoRemote,
		},
		{
			name: "未推送优先于未提交变更",
			snap: repo.Snapshot{HasRemote: true, HasUpstream: true, Ahead: 2, Staged: 1},
			want: repo.CategoryUnpushed,
		},
		{
			name: "有远程但当前分支从未推送（无 upstream）",
			snap: repo.Snapshot{HasRemote: true, HasUpstream: false, Ahead: 0},
			want: repo.CategoryUnpushed,
		},
		{
			name: "仅 staged 非空即脏",
			snap: repo.Snapshot{HasRemote: true, HasUpstream: true, Staged: 1},
			want: repo.CategoryDirty,
		},
		{
			name: "仅 modified 非空即脏",
			snap: repo.Snapshot{HasRemote: true, HasUpstream: true, Modified: 1},
			want: repo.CategoryDirty,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := repo.Classify(tt.snap); got != tt.want {
				t.Fatalf("Classify(%+v) = %v, want %v", tt.snap, got, tt.want)
			}
		})
	}
}

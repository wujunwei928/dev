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
			snap: repo.Snapshot{HasRemote: true, Branches: []repo.Branch{
				{Name: "main", HasUpstream: true, Ahead: 1},
			}},
			want: repo.CategoryUnpushed,
		},
		{
			name: "未提交变更：已推送但工作区有 untracked",
			snap: repo.Snapshot{HasRemote: true, Branches: []repo.Branch{
				{Name: "main", HasUpstream: true},
			}, Untracked: 2},
			want: repo.CategoryDirty,
		},
		{
			name: "已同步：已推送且工作区干净",
			snap: repo.Snapshot{HasRemote: true, Branches: []repo.Branch{
				{Name: "main", HasUpstream: true},
			}},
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
			snap: repo.Snapshot{HasRemote: true, Branches: []repo.Branch{
				{Name: "main", HasUpstream: true, Ahead: 2},
			}, Staged: 1},
			want: repo.CategoryUnpushed,
		},
		{
			name: "有远程但当前分支从未推送（无 upstream）",
			snap: repo.Snapshot{HasRemote: true, Branches: []repo.Branch{
				{Name: "main"},
			}},
			want: repo.CategoryUnpushed,
		},
		{
			name: "仅 staged 非空即脏",
			snap: repo.Snapshot{HasRemote: true, Branches: []repo.Branch{
				{Name: "main", HasUpstream: true},
			}, Staged: 1},
			want: repo.CategoryDirty,
		},
		{
			name: "仅 modified 非空即脏",
			snap: repo.Snapshot{HasRemote: true, Branches: []repo.Branch{
				{Name: "main", HasUpstream: true},
			}, Modified: 1},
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

// 接缝 B 边缘矩阵（#13）：推送判定覆盖所有本地分支，detached/零提交/stash 归档。
func TestClassifyBranchScopeAndEdges(t *testing.T) {
	pushedMain := repo.Branch{Name: "main", HasUpstream: true}
	tests := []struct {
		name string
		snap repo.Snapshot
		want repo.Category
	}{
		{
			name: "多分支：当前分支已推送，功能分支无 upstream",
			snap: repo.Snapshot{HasRemote: true, Branches: []repo.Branch{
				pushedMain,
				{Name: "feat-a"},
				{Name: "feat-b"},
			}},
			want: repo.CategoryUnpushed,
		},
		{
			name: "多分支：任一分支领先 upstream",
			snap: repo.Snapshot{HasRemote: true, Branches: []repo.Branch{
				pushedMain,
				{Name: "feat", HasUpstream: true, Ahead: 3},
			}},
			want: repo.CategoryUnpushed,
		},
		{
			name: "多分支：全部已推送且工作区干净",
			snap: repo.Snapshot{HasRemote: true, Branches: []repo.Branch{
				pushedMain,
				{Name: "feat", HasUpstream: true},
			}},
			want: repo.CategorySynced,
		},
		{
			name: "多分支：未推送优先于未提交变更",
			snap: repo.Snapshot{HasRemote: true, Branches: []repo.Branch{
				pushedMain,
				{Name: "feat"},
			}, Untracked: 1},
			want: repo.CategoryUnpushed,
		},
		{
			name: "detached HEAD：提交不可达任何远程",
			snap: repo.Snapshot{HasRemote: true, Detached: true, Branches: []repo.Branch{
				pushedMain,
			}},
			want: repo.CategoryUnpushed,
		},
		{
			name: "detached HEAD：提交可达远程、工作区干净",
			snap: repo.Snapshot{HasRemote: true, Detached: true, DetachedPushed: true, Branches: []repo.Branch{
				pushedMain,
			}},
			want: repo.CategorySynced,
		},
		{
			name: "detached HEAD：提交可达远程但工作区脏",
			snap: repo.Snapshot{HasRemote: true, Detached: true, DetachedPushed: true, Branches: []repo.Branch{
				pushedMain,
			}, Modified: 1},
			want: repo.CategoryDirty,
		},
		{
			name: "零提交×无远程：归无远程",
			snap: repo.Snapshot{Branch: "main", ZeroCommits: true},
			want: repo.CategoryNoRemote,
		},
		{
			name: "零提交×无远程×工作区有文件：无远程优先",
			snap: repo.Snapshot{Branch: "main", ZeroCommits: true, Untracked: 2},
			want: repo.CategoryNoRemote,
		},
		{
			name: "零提交×有远程×工作区干净：归已同步",
			snap: repo.Snapshot{HasRemote: true, Branch: "main", ZeroCommits: true},
			want: repo.CategorySynced,
		},
		{
			name: "零提交×有远程×工作区有文件：归未提交变更",
			snap: repo.Snapshot{HasRemote: true, Branch: "main", ZeroCommits: true, Untracked: 3},
			want: repo.CategoryDirty,
		},
		{
			name: "stash 非空且其余干净：归未提交变更",
			snap: repo.Snapshot{HasRemote: true, Branches: []repo.Branch{
				pushedMain,
			}, Stash: 2},
			want: repo.CategoryDirty,
		},
		{
			name: "stash 非空但有未推送分支：未推送优先",
			snap: repo.Snapshot{HasRemote: true, Branches: []repo.Branch{
				pushedMain,
				{Name: "feat", HasUpstream: true, Ahead: 1},
			}, Stash: 1},
			want: repo.CategoryUnpushed,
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

package repo

import "testing"

// 接缝 B（spec 故事 24）：upstream:track 的领先/落后解析。
// 形如 "ahead 3"、"behind 2"、"ahead 1, behind 2"；同步与 gone 均为 0。
func TestParseTrack(t *testing.T) {
	tests := []struct {
		track  string
		ahead  int
		behind int
	}{
		{track: "", ahead: 0, behind: 0},
		{track: "gone", ahead: 0, behind: 0},
		{track: "ahead 3", ahead: 3, behind: 0},
		{track: "behind 2", ahead: 0, behind: 2},
		{track: "ahead 1, behind 2", ahead: 1, behind: 2},
	}
	for _, tt := range tests {
		ahead, behind := parseTrack(tt.track)
		if ahead != tt.ahead || behind != tt.behind {
			t.Fatalf("parseTrack(%q) = %d, %d; want %d, %d", tt.track, ahead, behind, tt.ahead, tt.behind)
		}
	}
}

// 接缝 B（spec 故事 24 + 紧凑摘要方案）："推送"列摘要——无问题显示 同步 / 落后远程 N
// （behind=0 不显示）；单问题完整内联；多问题折叠为计数。
func TestPushSummary(t *testing.T) {
	pushedMain := Branch{Name: "main", HasUpstream: true}
	tests := []struct {
		name string
		snap Snapshot
		want string
	}{
		{
			name: "已同步且干净：显示同步",
			snap: Snapshot{HasRemote: true, Branches: []Branch{pushedMain}},
			want: "同步",
		},
		{
			name: "已同步且落后：仅显示落后远程标记",
			snap: Snapshot{HasRemote: true, Branches: []Branch{pushedMain}, Behind: 2},
			want: "落后远程 2",
		},
		{
			name: "单分支领先：完整内联，落后并列",
			snap: Snapshot{HasRemote: true, Branches: []Branch{{Name: "main", HasUpstream: true, Ahead: 27}}, Behind: 2},
			want: "main 领先 27、落后远程 2",
		},
		{
			name: "单分支从未推送：完整内联",
			snap: Snapshot{HasRemote: true, Branches: []Branch{{Name: "feat/x", HasUpstream: false}}},
			want: "feat/x 从未推送",
		},
		{
			name: "多分支未推送：折叠为计数",
			snap: Snapshot{HasRemote: true, Branches: []Branch{
				{Name: "master", HasUpstream: true, Ahead: 2},
				{Name: "feat/a", HasUpstream: false},
				{Name: "feat/b", HasUpstream: false},
			}},
			want: "3 分支未推送",
		},
		{
			name: "detached 与分支混合：按项计数",
			snap: Snapshot{HasRemote: true, Detached: true, DetachedPushed: false, Branches: []Branch{
				{Name: "feat/a", HasUpstream: false},
			}},
			want: "2 项未推送",
		},
		{
			name: "无远程 / 零提交：占位符",
			snap: Snapshot{HasRemote: false},
			want: "-",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pushSummary(tt.snap); got != tt.want {
				t.Fatalf("pushSummary(%+v) = %q, want %q", tt.snap, got, tt.want)
			}
		})
	}
}

// 接缝 B（紧凑摘要方案）：表下"分支明细"行——仅多问题仓库补全明细；
// 从未推送 ≤3 个全列、>3 个列前二 + 总数；落后仅在明细行追加。
func TestPushDetail(t *testing.T) {
	tests := []struct {
		name string
		snap Snapshot
		want string
	}{
		{
			name: "单问题（内联已完整）：无明细",
			snap: Snapshot{HasRemote: true, Branches: []Branch{{Name: "main", HasUpstream: true, Ahead: 1}}},
			want: "",
		},
		{
			name: "多问题：领先与从未推送分号分隔，落后追加",
			snap: Snapshot{HasRemote: true, Behind: 1, Branches: []Branch{
				{Name: "master", HasUpstream: true, Ahead: 2},
				{Name: "feat/a", HasUpstream: false},
				{Name: "feat/b", HasUpstream: false},
			}},
			want: "master 领先 2；feat/a、feat/b 从未推送；落后远程 1",
		},
		{
			name: "从未推送超过 3 个：列前二加总数",
			snap: Snapshot{HasRemote: true, Branches: []Branch{
				{Name: "a", HasUpstream: false},
				{Name: "b", HasUpstream: false},
				{Name: "c", HasUpstream: false},
				{Name: "d", HasUpstream: false},
			}},
			want: "a、b 等 4 个分支从未推送",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pushDetail(tt.snap); got != tt.want {
				t.Fatalf("pushDetail(%+v) = %q, want %q", tt.snap, got, tt.want)
			}
		})
	}
}

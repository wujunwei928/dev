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

// 接缝 B（spec 故事 24）："领先"列的行内附加标记——落后 N 与领先标记并列展示
// （与 stash 列风格一致的确定性事实），behind=0 不显示。
func TestPushStateBehind(t *testing.T) {
	pushedMain := Branch{Name: "main", HasUpstream: true}
	tests := []struct {
		name string
		snap Snapshot
		want string
	}{
		{
			name: "已同步且落后：仅显示落后标记",
			snap: Snapshot{HasRemote: true, Branches: []Branch{pushedMain}, Behind: 2},
			want: "落后 2",
		},
		{
			name: "领先且落后：并列展示",
			snap: Snapshot{HasRemote: true, Branches: []Branch{{Name: "main", HasUpstream: true, Ahead: 1}}, Behind: 2},
			want: "main+1、落后 2",
		},
		{
			name: "behind=0 不显示",
			snap: Snapshot{HasRemote: true, Branches: []Branch{pushedMain}},
			want: "0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pushState(tt.snap); got != tt.want {
				t.Fatalf("pushState(%+v) = %q, want %q", tt.snap, got, tt.want)
			}
		})
	}
}

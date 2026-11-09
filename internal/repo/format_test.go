package repo_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/wujunwei928/dev/internal/repo"
)

// 接缝 B（#15）：--sort 键解析。空串与 default 都表示各组默认；非法取值报错。
func TestParseSortKey(t *testing.T) {
	tests := []struct {
		in      string
		want    repo.SortKey
		wantErr bool
	}{
		{in: "", want: repo.SortDefault},
		{in: "default", want: repo.SortDefault},
		{in: "size", want: repo.SortSize},
		{in: "time", want: repo.SortTime},
		{in: "commits", want: repo.SortCommits},
		{in: "bogus", wantErr: true},
		{in: "Size", wantErr: true}, // 大小写敏感
	}
	for _, tt := range tests {
		got, err := repo.ParseSortKey(tt.in)
		if tt.wantErr {
			if err == nil {
				t.Fatalf("ParseSortKey(%q) 应报错，实际 %v", tt.in, got)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Fatalf("ParseSortKey(%q) = %v, %v; want %v", tt.in, got, err, tt.want)
		}
	}
}

// 接缝 B（#15）：字节数的人读格式（1024 进制，1 位小数）。
func TestHumanBytes(t *testing.T) {
	tests := []struct {
		in   int64
		want string
	}{
		{in: 0, want: "0 B"},
		{in: 512, want: "512 B"},
		{in: 1023, want: "1023 B"},
		{in: 1024, want: "1.0 KB"},
		{in: 1536, want: "1.5 KB"},
		{in: 2 << 20, want: "2.0 MB"},
		{in: 3 << 30, want: "3.0 GB"},
		{in: 5 << 40, want: "5.0 TB"},
	}
	for _, tt := range tests {
		if got := repo.HumanBytes(tt.in); got != tt.want {
			t.Fatalf("HumanBytes(%d) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// 接缝 B（#15）：最后活动时间显示——当年 MM-DD、跨年 YYYY-MM、无提交 "-"。
func TestFormatActivity(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		in   string
		want string
	}{
		{in: "2026-01-05T10:00:00Z", want: "01-05"},
		{in: "2026-11-09T09:30:00+08:00", want: "11-09"},
		{in: "2020-05-01T12:00:00+08:00", want: "2020-05"},
		{in: "", want: "-"},
		{in: "garbage", want: "-"}, // 无法解析（零值）按无活动处理
	}
	for _, tt := range tests {
		at, _ := time.Parse(time.RFC3339, tt.in)
		if got := repo.FormatActivity(repo.ActivityTime(at), now); got != tt.want {
			t.Fatalf("FormatActivity(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// 接缝 B（LastActivity 内存类型）：ActivityTime 的 JSON 契约——RFC3339 字符串、
// 零值（零提交仓库）序列化为空串，可无损往返（脚本消费方反序列化不报错）。
func TestActivityTimeJSON(t *testing.T) {
	// 非零：RFC3339 字符串（保留原时区偏移，与既有输出格式一致）
	at := repo.ActivityTime(time.Date(2020, 5, 1, 12, 0, 0, 0, time.FixedZone("", 8*3600)))
	b, err := json.Marshal(at)
	if err != nil {
		t.Fatalf("marshal 失败: %v", err)
	}
	if want := `"2020-05-01T12:00:00+08:00"`; string(b) != want {
		t.Fatalf("ActivityTime JSON = %s, want %s", b, want)
	}
	var back repo.ActivityTime
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("unmarshal 失败: %v", err)
	}
	if !time.Time(back).Equal(time.Time(at)) {
		t.Fatalf("往返不等: %v != %v", time.Time(back), time.Time(at))
	}

	// 零值：空串而非 time.Time 默认的 "0001-01-01T00:00:00Z"
	b, err = json.Marshal(repo.ActivityTime{})
	if err != nil || string(b) != `""` {
		t.Fatalf("零值 JSON = %s, %v; want \"\"", b, err)
	}
	if err := json.Unmarshal([]byte(`""`), &back); err != nil || !time.Time(back).IsZero() {
		t.Fatalf("空串反序列化 = %v, %v; want 零值", time.Time(back), err)
	}
}

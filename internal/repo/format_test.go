package repo_test

import (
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
		{in: "garbage", want: "-"}, // 无法解析按无活动处理
	}
	for _, tt := range tests {
		if got := repo.FormatActivity(tt.in, now); got != tt.want {
			t.Fatalf("FormatActivity(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

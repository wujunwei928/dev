package cmd

import (
	"bufio"
	"bytes"
	"slices"
	"strings"
	"testing"
	"unicode"
)

func TestWSLNoninteractiveGuards(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"plan", "--json"}, "--distro"},
		{[]string{"compact", "--yes"}, "--distro"},
		{[]string{"compact", "--distro", "Lab (测试)", "--json"}, "--yes"},
	}
	for _, tc := range tests {
		cmd := NewCmdWSL()
		var out bytes.Buffer
		cmd.SetArgs(tc.args)
		cmd.SetIn(strings.NewReader(""))
		cmd.SetOut(&out)
		cmd.SetErr(&bytes.Buffer{})
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("Execute(%v) = %v, want %s", tc.args, err, tc.want)
		}
		if out.Len() != 0 {
			t.Errorf("unexpected standard output: %q", out.String())
		}
	}
}

func TestWSLInteractiveChoice(t *testing.T) {
	options := []string{"测试 A", "Lab B"}
	for _, tc := range []struct {
		input string
		want  int
	}{{"9\n2\n", 1}, {"0\n", -1}, {"", -1}} {
		var out bytes.Buffer
		choice, err := wslChoose(bufio.NewReader(strings.NewReader(tc.input)), &out, "选择", options)
		if err != nil || choice != tc.want {
			t.Fatalf("choice for %q = %d, %v; want %d", tc.input, choice, err, tc.want)
		}
	}
}

func TestWSLTableAlignsByDisplayWidth(t *testing.T) {
	rows := [][]string{
		{"发行版", "版本", "状态", "VHDX", "宿主卷可用空间"},
		{"Ubuntu", "2", "Running", `D:\a\ext4.vhdx (1.00 GiB)`, `D:\ (1.00 GiB)`},
		{"docker-desktop", "2", "Stopped", "由 Docker Desktop 管理", "-"},
	}
	var out bytes.Buffer
	if err := printWSLTable(&out, rows); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != len(rows) {
		t.Fatalf("printed %d lines, want %d:\n%s", len(lines), len(rows), out.String())
	}
	// 各列宽度为 14、4、7、25，列间两个空格；表头和含中文的单元格都要落在同样的起点。
	want := []int{0, 16, 22, 31, 58}
	for i, line := range lines {
		if got := wslTestColumnStarts(line); !slices.Equal(got, want) {
			t.Errorf("row %d column starts = %v, want %v:\n%s", i, got, want, out.String())
		}
	}
}

// wslTestColumnStarts 返回一行里各列起点的显示宽度：列间至少两个空格，汉字占两格。
func wslTestColumnStarts(line string) []int {
	var starts []int
	spaces, width := 2, 0
	for _, r := range line {
		if r == ' ' {
			spaces++
			width++
			continue
		}
		if spaces >= 2 {
			starts = append(starts, width)
		}
		spaces = 0
		width++
		if unicode.Is(unicode.Han, r) {
			width++
		}
	}
	return starts
}

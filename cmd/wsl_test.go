package cmd

import (
	"bufio"
	"bytes"
	"strings"
	"testing"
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

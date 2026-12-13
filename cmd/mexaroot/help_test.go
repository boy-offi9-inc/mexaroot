package main

import (
	"os"
	"testing"

	"github.com/boy-offi9-inc/mexaroot/internal/ui"
)

func TestWantsHelp(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"exec", "-h"}, true},
		{[]string{"exec", "--help"}, true},
		{[]string{"forward", "8080", "127.0.0.1", "3000"}, false},
		{[]string{"push"}, false},
		{[]string{"exec", "--stream", "-h"}, true},
	}
	for _, c := range cases {
		if got := wantsHelp(c.args); got != c.want {
			t.Errorf("wantsHelp(%v) = %v, want %v", c.args, got, c.want)
		}
	}
}

func TestPrintCommandHelpOffline(t *testing.T) {
	// a command missing from usageLines still gets output, not a panic
	s := ui.New(os.Stdout, true)
	printCommandHelp(os.Stdout, s, "nosuchthing")
	printCommandHelp(os.Stdout, s, "exec")
}

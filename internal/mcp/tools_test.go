package mcp

import (
	"sort"
	"testing"

	"github.com/boy-offi9-inc/mexaroot/internal/client"
	"github.com/boy-offi9-inc/mexaroot/internal/wire"
)

// The device's negotiated capabilities must gate registration: a tool the
// token cannot back is hidden from tools/list AND uncallable, not merely
// refused after an advertised call fails.
func TestRequiredCap(t *testing.T) {
	cases := map[string]string{
		"exec":          wire.CapabilityExec,
		"push":          "files.write",
		"pull":          wire.CapabilityFile,
		"status":        "",
		"list_runtimes": "",
		"shell_input":   "",
	}
	for name, want := range cases {
		if got := requiredCap(name); got != want {
			t.Errorf("requiredCap(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestHasCapability(t *testing.T) {
	c := &client.Client{Capabilities: []string{wire.CapabilityFile}}
	if !hasCapability(c, wire.CapabilityFile) {
		t.Error("expected the file capability to match")
	}
	if hasCapability(c, wire.CapabilityExec) {
		t.Error("exec must not match a file-only capability set")
	}
	if hasCapability(&client.Client{}, wire.CapabilityFile) {
		t.Error("empty capability set must match nothing")
	}
}

func defsFor(names ...string) []toolDef {
	out := make([]toolDef, 0, len(names))
	for _, n := range names {
		out = append(out, toolDef{tool: Tool{Name: n}})
	}
	return out
}

func registeredNames(s *Server) []string {
	var out []string
	for _, tool := range s.listTools() {
		out = append(out, tool.Name)
	}
	sort.Strings(out) // listTools walks a map: order is not stable across runs
	return out
}

func namesEqual(a, b []string) bool {
	a = append([]string(nil), a...)
	b = append([]string(nil), b...)
	sort.Strings(a)
	sort.Strings(b)
	return namesUnsortedEqual(a, b)
}

func namesUnsortedEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestFilterToolsHidesUnbackedTools(t *testing.T) {
	full := &client.Client{Capabilities: []string{wire.CapabilityExec, wire.CapabilityFile, wire.CapabilitySession, "files.write"}}
	readonly := &client.Client{Capabilities: []string{wire.CapabilityFile}}
	empty := &client.Client{}

	all := defsFor("exec", "push", "pull", "status", "list_runtimes")

	s := NewServer(false)
	for _, d := range filterTools(all, full, nil) {
		s.Register(d.tool, d.handler)
	}
	if got := registeredNames(s); !namesEqual(got, []string{"exec", "push", "pull", "status", "list_runtimes"}) {
		t.Errorf("full-cap device: got %v", got)
	}

	s2 := NewServer(false)
	for _, d := range filterTools(all, readonly, nil) {
		s2.Register(d.tool, d.handler)
	}
	if got := registeredNames(s2); !namesEqual(got, []string{"pull", "status", "list_runtimes"}) {
		t.Errorf("read-only device: got %v (exec and push must be hidden)", got)
	}

	s3 := NewServer(false)
	for _, d := range filterTools(all, empty, nil) {
		s3.Register(d.tool, d.handler)
	}
	if got := registeredNames(s3); !namesEqual(got, []string{"status", "list_runtimes"}) {
		t.Errorf("no-cap device: got %v (exec/push/pull must be hidden)", got)
	}
}

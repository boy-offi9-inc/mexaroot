package main

import (
	"reflect"
	"testing"
)

func TestSplitAllowBareHosts(t *testing.T) {
	got := splitAllow(" example.com , 10.0.0.5 ")
	want := []string{"example.com", "10.0.0.5"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitAllow = %v, want %v", got, want)
	}
}

func TestSplitAllowStripsPortSuffix(t *testing.T) {
	// the wildcard-port typo must not survive: it would never match and
	// silently replace the loopback default
	got := splitAllow("127.0.0.1:*,example.com:443")
	want := []string{"127.0.0.1", "example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitAllow = %v, want %v", got, want)
	}
}

func TestSplitAllowEmptyAndBlankEntries(t *testing.T) {
	if got := splitAllow(""); got != nil {
		t.Fatalf("splitAllow(\"\") = %v, want nil", got)
	}
	if got := splitAllow(" , ,"); len(got) != 0 {
		t.Fatalf("splitAllow(\" , ,\") = %v, want empty", got)
	}
}

func TestSplitAllowKeepsWildcard(t *testing.T) {
	got := splitAllow("*")
	want := []string{"*"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitAllow(\"*\") = %v, want %v", got, want)
	}
}

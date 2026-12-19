package sysenv

import (
	"reflect"
	"testing"
)

func TestApplyOnlyReportsChangedNames(t *testing.T) {
	env := map[string]string{"KEEP": "same", "OLD": "1"}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	set := func(k, v string) error { env[k] = v; return nil }
	changed, err := apply(map[string]string{"KEEP": "same", "OLD": "2", "NEW": "x", "": "skip", "BAD=NAME": "skip"}, lookup, set)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(changed, []string{"NEW", "OLD"}) {
		t.Fatalf("changed = %v", changed)
	}
	if env["OLD"] != "2" || env["NEW"] != "x" || env["KEEP"] != "same" {
		t.Fatalf("env = %v", env)
	}
}

func TestMergePathSystemFirstAndDropsEmpty(t *testing.T) {
	got := mergePath(`C:\Windows;;C:\Tools`, `C:\Users\me\bin;`)
	if got != `C:\Windows;C:\Tools;C:\Users\me\bin` {
		t.Fatalf("mergePath = %q", got)
	}
}

package main

import (
	"errors"
	"testing"
)

func TestResolveRequestUsesLiveCatalog(t *testing.T) {
	for _, suffix := range []string{"-fast", "-ultrafast"} {
		t.Run(suffix, func(t *testing.T) {
			available := true
			calls := 0
			models := func() ([]byte, error) {
				calls++
				if available {
					return []byte(`{"ok":true,"result":{"credentials":[{"provider":"codex","models":["future"]}]}}`), nil
				}
				return []byte(`{"ok":true,"result":{"credentials":[]}}`), nil
			}
			if _, ok := resolveRequest("future", models); ok || calls != 0 {
				t.Fatal("ordinary request consulted the model catalog")
			}
			if got, ok := resolveRequest("future"+suffix+"(xhigh)", models); !ok || got != "future(xhigh)" || calls != 1 {
				t.Fatalf("registered request: %q, %v, calls=%d", got, ok, calls)
			}
			available = false
			if _, ok := resolveRequest("future"+suffix+"(xhigh)", models); ok || calls != 2 {
				t.Fatal("unregistered model was resolved from stale state")
			}
		})
	}
}

func TestResolveRequestFailsClosed(t *testing.T) {
	for _, suffix := range []string{"-fast", "-ultrafast"} {
		for _, fetch := range []func() ([]byte, error){
			func() ([]byte, error) { return nil, errors.New("unavailable") },
			func() ([]byte, error) { return []byte(`{"ok":false}`), nil },
		} {
			if _, ok := resolveRequest("future"+suffix, fetch); ok {
				t.Fatal("resolved despite a failed catalog lookup")
			}
		}
	}
}

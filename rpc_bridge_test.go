package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestBridgeHeaderScrubbing(t *testing.T) {
	clearRequests()
	defer clearRequests()
	for _, requested := range []string{"future", "future-ultrafast", "other-provider-ultrafast"} {
		for _, header := range []string{bridgeHeader, strings.ToLower(bridgeHeader), strings.ToUpper(bridgeHeader)} {
			r := request("untracked", requested, requested, "/v1/messages")
			r.SourceFormat, r.ToFormat = "claude", "codex"
			r.Headers = map[string][]string{header: {bridgeMarker}, "User-Header": {"keep"}}
			for _, result := range []map[string]any{before(r, catalog("future", "future-ultrafast")), after(r)} {
				if !reflect.DeepEqual(result, map[string]any{"ClearHeaders": []string{bridgeHeader}}) {
					t.Errorf("untracked request retained/created marker: %v", result)
				}
			}
			if r.Headers["User-Header"][0] != "keep" || len(r.Headers) != 2 {
				t.Fatal("input headers mutated")
			}
		}
	}
	// An unrelated source/target format still cannot carry the reserved marker.
	r := request("other-format", "other", "other", "/other")
	r.SourceFormat, r.ToFormat = "other", "other"
	r.Headers = map[string][]string{strings.ToLower(bridgeHeader): {bridgeMarker}}
	if before(r, catalog())["ClearHeaders"] == nil || after(r)["ClearHeaders"] == nil {
		t.Fatal("unsupported request kept client marker")
	}
}

func TestBridgeOnlyMarksProvenDynamicUltrafast(t *testing.T) {
	clearRequests()
	defer clearRequests()
	finalizerBridge.Store(true)
	defer finalizerBridge.Store(false)
	for _, tc := range []struct{ suffix, source, path, tier string }{
		{"-ultrafast", "claude", "/v1/messages", "ultrafast"},
		{"-fast", "claude", "/v1/messages", "priority"},
		{"-ultrafast", "openai-response", "/v1/responses", "ultrafast"},
		{"-ultrafast", "openai", "/v1/chat/completions", "ultrafast"},
	} {
		r := request(tc.path+tc.suffix, "team/future"+tc.suffix+"(xhigh)", "team/future(xhigh)", tc.path)
		r.SourceFormat, r.ToFormat = tc.source, "codex"
		r.Headers = map[string][]string{bridgeHeader: {"client-controlled"}}
		if result := before(r, catalog("team/future")); result["Terminate"] == true || result["ClearHeaders"] == nil {
			t.Fatalf("valid dynamic request rejected or client marker trusted: %v", result)
		}
		for attempt := 0; attempt < 2; attempt++ {
			result := after(r)
			body, ok := result["Body"].([]byte)
			var decoded map[string]any
			if !ok || json.Unmarshal(body, &decoded) != nil || decoded["service_tier"] != tc.tier || decoded["model"] != "unchanged-fast" {
				t.Fatalf("incorrect body: %s", body)
			}
			wantMarker := tc.source == "claude" && tc.tier == "ultrafast"
			if wantMarker {
				if !reflect.DeepEqual(result["Headers"], map[string][]string{bridgeHeader: {bridgeMarker}}) {
					t.Fatalf("verified request missing marker: %v", result)
				}
			} else if _, exists := result["Headers"]; exists {
				t.Fatalf("unrelated request gained marker: %v", result)
			}
			if result["ClearHeaders"] == nil {
				t.Fatal("client marker not cleared before native host applies update")
			}
		}
		forget(r.RequestID)
		if _, ok := after(r)["Headers"]; ok {
			t.Fatal("completed request created marker")
		}
	}
}

func TestBridgeDisableBetweenHooksFailsClosed(t *testing.T) {
	clearRequests()
	defer clearRequests()
	defer finalizerBridge.Store(false)
	finalizerBridge.Store(false)
	r := request("bridge-toggle", "future-ultrafast", "future", "/v1/messages")
	r.SourceFormat, r.ToFormat = "claude", "codex"
	if result := before(r, catalog("future")); result["StatusCode"] != 400 || len(after(r)) != 0 {
		t.Fatalf("bridge default was not closed: %v", result)
	}
	finalizerBridge.Store(true)
	before(r, catalog("future"))
	finalizerBridge.Store(false)
	if result := after(r); result["Terminate"] != true || result["Headers"] != nil {
		t.Fatalf("disabled bridge proceeded without final compensation: %v", result)
	}
}

func TestConcurrentBridgeRequests(t *testing.T) {
	clearRequests()
	defer clearRequests()
	finalizerBridge.Store(true)
	defer finalizerBridge.Store(false)
	var wg sync.WaitGroup
	for i := 0; i < 150; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			suffix := "-fast"
			if i%2 != 0 {
				suffix = "-ultrafast"
			}
			r := request(fmt.Sprintf("bridge-%d", i), "future"+suffix, "future", "/v1/messages")
			r.SourceFormat, r.ToFormat = "claude", "codex"
			before(r, catalog("future"))
			result := after(r)
			_, marked := result["Headers"]
			if result["Terminate"] == true || marked != (i%2 != 0) {
				t.Errorf("mixed bridge request %d was corrupted: %v", i, result)
			}
			forget(r.RequestID)
		}(i)
	}
	wg.Wait()
}

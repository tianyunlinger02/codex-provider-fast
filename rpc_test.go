package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
)

func catalog(models ...string) func() ([]byte, error) {
	payload, _ := json.Marshal(map[string]any{"ok": true, "result": map[string]any{"credentials": []any{map[string]any{"provider": "codex", "models": models}}}})
	return func() ([]byte, error) { return payload, nil }
}

func request(id, requested, model, path string) interceptRequest {
	return interceptRequest{RequestID: id, RequestedModel: requested, Model: model, SourceFormat: "openai-response", Body: []byte(`{"model":"unchanged-fast","input":"test","service_tier":"flex"}`), Metadata: map[string]any{"request_path": path}}
}

func TestProviderRouteAndInterceptor(t *testing.T) {
	clearRequests()
	defer clearRequests()
	models := catalog("team/future")
	route := routeDecision(routeRequest{SourceFormat: "openai-response", RequestedModel: "team/future-fast(xhigh)", Metadata: map[string]any{"request_path": "/v1/responses"}}, models)
	if route["Handled"] != true || route["Target"] != "codex" || route["TargetModel"] != "team/future(xhigh)" {
		t.Fatalf("unexpected route: %v", route)
	}
	r := request("host-request-1", "team/future-fast(xhigh)", "team/future(xhigh)", "/v1/responses")
	if len(before(r, models)) != 0 {
		t.Fatal("before hook must not mutate the request")
	}
	r.ToFormat = "codex"
	result := after(r)
	out, ok := result["Body"].([]byte)
	if !ok {
		t.Fatalf("missing injected body: %v", result)
	}
	var body map[string]any
	if err := json.Unmarshal(out, &body); err != nil {
		t.Fatal(err)
	}
	if body["model"] != "unchanged-fast" || body["input"] != "test" || body["service_tier"] != "priority" {
		t.Fatalf("unexpected payload changes: %v", body)
	}
	forget(r.RequestID)
	if len(after(r)) != 0 {
		t.Fatal("completed request retained state")
	}
}

func TestNoClientRouteMarkersAndNoStateBleed(t *testing.T) {
	clearRequests()
	defer clearRequests()
	models := catalog("future")
	r := request("host-request-1", "future-fast", "future", "/v1/responses")
	r.Metadata["fast_route_hit"] = true
	r.Body = []byte(`{"model":"future-fast","fast_route_hit":true}`)
	r.ToFormat = "codex"
	if len(after(r)) != 0 {
		t.Fatal("unseen request ID was trusted")
	}
	before(r, models)
	r.RequestID = "host-request-2"
	if len(after(r)) != 0 {
		t.Fatal("request state leaked across IDs")
	}
	r.RequestID = "host-request-1"
	r.RequestedModel = "future"
	if after(r)["Terminate"] != true {
		t.Fatal("recorded request model mismatch was not rejected")
	}
	r = request("host-request-3", "future-fast", "future-fast", "/v1/responses")
	before(r, models)
	r.ToFormat = "codex"
	if len(after(r)) != 0 {
		t.Fatal("wrong normalized model was trusted")
	}
}

func TestPathAndExplicitPrecedence(t *testing.T) {
	for _, path := range []string{"/v1/messages/count_tokens", "/v1/images/generations", ""} {
		if routeDecision(routeRequest{SourceFormat: "openai-response", RequestedModel: "future-fast", Metadata: map[string]any{"request_path": path}}, catalog("future"))["Handled"] != false {
			t.Fatalf("unexpected path match: %q", path)
		}
	}
	models := func() ([]byte, error) {
		return []byte(`{"ok":true,"result":{"credentials":[{"provider":"codex","models":["future"]},{"provider":"other","models":["future-fast"]}]}}`), nil
	}
	if routeDecision(routeRequest{SourceFormat: "openai-response", RequestedModel: "future-fast(xhigh)", Metadata: map[string]any{"request_path": "/v1/responses"}}, models)["Handled"] != false {
		t.Fatal("explicit fast alias did not win")
	}
	unavailableModels := func() ([]byte, error) { return nil, errors.New("offline") }
	if routeDecision(routeRequest{SourceFormat: "openai-response", RequestedModel: "future-fast", Metadata: map[string]any{"request_path": "/v1/responses"}}, unavailableModels)["Handled"] != false {
		t.Fatal("host error did not fail closed")
	}
}

func TestCompactAndInvalidBody(t *testing.T) {
	clearRequests()
	defer clearRequests()
	r := request("compact-id", "future-fast", "future", "/v1/responses/compact")
	before(r, catalog("future"))
	r.ToFormat = "openai-response"
	if _, ok := after(r)["Body"]; !ok {
		t.Fatal("compact not intercepted")
	}
	r.Body = []byte(`null`)
	if after(r)["Terminate"] != true {
		t.Fatal("invalid body not rejected")
	}
}

func TestCatalogChangesAfterRouteFailClosed(t *testing.T) {
	clearRequests()
	defer clearRequests()
	good := catalog("future")
	route := routeRequest{SourceFormat: "openai-response", RequestedModel: "future-fast", Metadata: map[string]any{"request_path": "/v1/responses"}}
	if routeDecision(route, good)["Handled"] != true {
		t.Fatal("route not handled")
	}
	for name, lookup := range map[string]func() ([]byte, error){
		"failure":        func() ([]byte, error) { return nil, errors.New("offline") },
		"base removed":   catalog(),
		"explicit added": catalog("future", "future-fast"),
	} {
		r := request("host-"+name, "future-fast", "future", "/v1/responses")
		if before(r, lookup)["Terminate"] != true {
			t.Errorf("%s: normalized request was not rejected", name)
		}
	}
	// Explicit names are not rewritten, regardless of catalog availability.
	r := request("explicit", "future-fast", "future-fast", "/v1/responses")
	if len(before(r, func() ([]byte, error) { t.Fatal("explicit request queried catalog"); return nil, nil })) != 0 {
		t.Fatal("explicit request changed")
	}
}

func TestRecordedAfterMismatchesFailClosed(t *testing.T) {
	clearRequests()
	defer clearRequests()
	original := request("recorded", "future-fast", "future", "/v1/responses")
	before(original, catalog("future"))
	original.ToFormat = "codex"
	for name, mutate := range map[string]func(*interceptRequest){
		"requested":     func(r *interceptRequest) { r.RequestedModel = "other-fast" },
		"format":        func(r *interceptRequest) { r.SourceFormat = "openai" },
		"target format": func(r *interceptRequest) { r.ToFormat = "openai" },
		"empty target":  func(r *interceptRequest) { r.Model = "" },
		"path":          func(r *interceptRequest) { r.Metadata = map[string]any{"request_path": "/other"} },
	} {
		r := original
		mutate(&r)
		if after(r)["Terminate"] != true {
			t.Errorf("%s mismatch not rejected", name)
		}
	}
}

func TestConcurrentCatalogChanges(t *testing.T) {
	clearRequests()
	defer clearRequests()
	var wg sync.WaitGroup
	for i := 0; i < 300; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := request(fmt.Sprintf("changed-%d", i), "future-fast", "future", "/v1/responses")
			lookup := catalog("future")
			if i%3 == 1 {
				lookup = catalog("future", "future-fast")
			}
			if i%3 == 2 {
				lookup = func() ([]byte, error) { return nil, errors.New("unavailable") }
			}
			result := before(r, lookup)
			if i%3 != 0 {
				if result["Terminate"] != true {
					t.Errorf("%d: failed lookup not rejected", i)
				}
			} else {
				r.ToFormat = "codex"
				if _, ok := after(r)["Body"]; !ok {
					t.Errorf("%d: priority not set", i)
				}
			}
			forget(r.RequestID)
		}(i)
	}
	wg.Wait()
}

func TestUnsupportedMethodAllowsHostReload(t *testing.T) {
	for _, tc := range []struct{ method, input, code string }{
		{"plugin.quiesce", `{}`, "unknown_method"},
		{"unknown.method", `{}`, "unknown_method"},
		{"model.route", `invalid`, "plugin_error"},
		{"management.handle", `invalid`, "plugin_error"},
	} {
		out, err := dispatch(tc.method, []byte(tc.input))
		var response struct {
			OK    bool                  `json:"ok"`
			Error struct{ Code string } `json:"error"`
		}
		if err != nil || json.Unmarshal(out, &response) != nil || response.OK || response.Error.Code != tc.code {
			t.Errorf("unexpected error for %s: %s, %v", tc.method, out, err)
		}
	}
}

func TestSpeedTiersAndEntryFormats(t *testing.T) {
	clearRequests()
	defer clearRequests()
	for _, speed := range []struct{ suffix, tier string }{{"-fast", "priority"}, {"-ultrafast", "ultrafast"}} {
		for _, entry := range []struct{ path, source, target string }{
			{"/v1/responses", "openai-response", "codex"},
			{"/v1/chat/completions", "openai", "codex"},
			{"/v1/responses/compact", "openai-response", "openai-response"},
			{"/v1/messages", "claude", "codex"},
		} {
			t.Run(speed.suffix+entry.path, func(t *testing.T) {
				r := request(speed.suffix+entry.path, "team/future"+speed.suffix+"(xhigh)", "team/future(xhigh)", entry.path)
				r.SourceFormat = entry.source
				models := catalog("team/future")
				route := routeDecision(routeRequest{RequestedModel: r.RequestedModel, SourceFormat: r.SourceFormat, Metadata: r.Metadata}, models)
				if route["Handled"] != true || route["TargetModel"] != r.Model {
					t.Fatalf("unexpected route: %v", route)
				}
				result := before(r, models)
				r.ToFormat = entry.target
				if entry.source == "claude" && speed.tier == "ultrafast" {
					if result["Terminate"] != true || result["StatusCode"] != 400 || len(after(r)) != 0 {
						t.Fatalf("Claude ultrafast was not rejected without pending state: %v", result)
					}
					return
				}
				if len(result) != 0 {
					t.Fatalf("unexpected before mutation: %v", result)
				}
				// After-auth model names may be resolved aliases without the prefix.
				r.Model = "actual-upstream(xhigh)"
				for attempt := 0; attempt < 2; attempt++ {
					body, ok := after(r)["Body"].([]byte)
					var decoded map[string]any
					if !ok || json.Unmarshal(body, &decoded) != nil || decoded["service_tier"] != speed.tier || decoded["model"] != "unchanged-fast" {
						t.Fatalf("wrong payload: %s", body)
					}
				}
				forget(r.RequestID)
			})
		}
	}
}

func TestUltrafastExplicitPrecedenceAndCatalogChanges(t *testing.T) {
	clearRequests()
	defer clearRequests()
	r := request("ultra", "future-ultrafast(xhigh)", "future(xhigh)", "/v1/responses")
	route := routeRequest{RequestedModel: r.RequestedModel, SourceFormat: r.SourceFormat, Metadata: r.Metadata}
	if routeDecision(route, catalog("future", "future-ultrafast"))["Handled"] != false {
		t.Fatal("explicit ultrafast did not win")
	}
	for _, lookup := range []func() ([]byte, error){
		catalog(),
		catalog("future", "future-ultrafast"),
		func() ([]byte, error) { return nil, errors.New("offline") },
	} {
		if before(r, lookup)["Terminate"] != true {
			t.Fatal("normalized ultrafast was allowed after catalog changed")
		}
	}
	r.Model = r.RequestedModel
	if len(before(r, func() ([]byte, error) { t.Fatal("explicit model queried catalog"); return nil, nil })) != 0 {
		t.Fatal("explicit ultrafast changed")
	}
	r.SourceFormat = "claude"
	r.Metadata = map[string]any{"request_path": "/v1/messages"}
	if len(before(r, catalog("future", "future-ultrafast"))) != 0 {
		t.Fatal("explicit Messages alias was rejected")
	}
}

func TestSpeedCannotChangeWithinRequest(t *testing.T) {
	clearRequests()
	defer clearRequests()
	r := request("same-id", "future-fast", "future", "/v1/responses")
	before(r, catalog("future"))
	r.RequestedModel = "future-ultrafast"
	if before(r, catalog("future"))["Terminate"] != true {
		t.Fatal("request ID was reused across tiers")
	}
	r.ToFormat = "codex"
	if after(r)["Terminate"] != true {
		t.Fatal("after accepted a different requested tier")
	}
}

func TestConcurrentInterceptors(t *testing.T) {
	clearRequests()
	defer clearRequests()
	models := catalog("future")
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			suffix, tier := "-fast", "priority"
			if i%2 != 0 {
				suffix, tier = "-ultrafast", "ultrafast"
			}
			r := request(fmt.Sprintf("request-%d", i), "future"+suffix, "future", "/v1/responses")
			before(r, models)
			r.ToFormat = "codex"
			body, ok := after(r)["Body"].([]byte)
			if !ok {
				t.Errorf("missing result %d", i)
				return
			}
			var decoded map[string]any
			if json.Unmarshal(body, &decoded) != nil || decoded["service_tier"] != tier {
				t.Errorf("wrong tier for request %d: %s", i, body)
			}
			forget(r.RequestID)
		}(i)
	}
	wg.Wait()
}

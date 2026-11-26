package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestPanelCapabilitiesAndVersion(t *testing.T) {
	for _, method := range []string{"plugin.register", "plugin.reconfigure"} {
		raw, err := dispatch(method, []byte(`{}`))
		var envelope struct {
			OK     bool `json:"ok"`
			Result struct {
				Schema       int               `json:"schema_version"`
				Metadata     map[string]string `json:"metadata"`
				Capabilities map[string]bool   `json:"capabilities"`
			} `json:"result"`
		}
		if err != nil || json.Unmarshal(raw, &envelope) != nil || !envelope.OK {
			t.Fatalf("invalid %s response: %s, %v", method, raw, err)
		}
		if envelope.Result.Schema != 10 || envelope.Result.Metadata["Name"] != pluginID || envelope.Result.Metadata["Version"] != pluginVersion {
			t.Fatalf("unexpected registration: %s", raw)
		}
		for _, capability := range []string{"model_router", "request_interceptor", "request_lifecycle_plugin", "management_api"} {
			if !envelope.Result.Capabilities[capability] {
				t.Errorf("missing capability %s", capability)
			}
		}
	}
}

func TestPanelResourceRegistrationWire(t *testing.T) {
	raw, err := dispatch("management.register", []byte(`{"ResourceBasePath":"/v0/resource/plugins/codex-provider-fast"}`))
	var envelope struct {
		OK     bool `json:"ok"`
		Result struct {
			Resources []map[string]string `json:"resources"`
		} `json:"result"`
	}
	if err != nil || json.Unmarshal(raw, &envelope) != nil || !envelope.OK || len(envelope.Result.Resources) != 1 {
		t.Fatalf("invalid resource registration: %s, %v", raw, err)
	}
	resource := envelope.Result.Resources[0]
	if len(resource) != 3 || resource["Path"] != "/ui" || resource["Menu"] != "Codex 动态加速" || resource["Description"] != "Fast / Ultrafast 用法与协议边界" {
		t.Fatalf("unexpected resource fields: %v", resource)
	}
	if bytes.Contains(raw, []byte(`"menus"`)) || bytes.Contains(raw, []byte(`"Method"`)) {
		t.Fatalf("resource used unsupported fields: %s", raw)
	}
}

func TestPanelHTTPResponseWire(t *testing.T) {
	raw, err := dispatch("management.handle", []byte(`{"Method":"GET","Path":"`+panelPath+`","Headers":{"Authorization":["private-test-input"]},"Query":{"token":["private-test-input"]}}`))
	var envelope struct {
		OK     bool               `json:"ok"`
		Result managementResponse `json:"result"`
	}
	if err != nil || json.Unmarshal(raw, &envelope) != nil || !envelope.OK {
		t.Fatalf("invalid management response: %s, %v", raw, err)
	}
	response := envelope.Result
	if response.StatusCode != 200 || len(response.Headers["Content-Type"]) != 1 || response.Headers["Content-Type"][0] != "text/html; charset=utf-8" || response.Headers["Cache-Control"][0] != "no-store" {
		t.Fatalf("unexpected HTTP response headers: %+v", response.Headers)
	}
	for _, expected := range []string{"<!doctype html>", "Codex 动态加速", "构建版本 " + pluginVersion, "priority", "ultrafast"} {
		if !bytes.Contains(response.Body, []byte(expected)) {
			t.Errorf("missing panel content: %q", expected)
		}
	}
	for _, excluded := range []string{"{{VERSION}}", "private-test-input", "<script", "<form", "https://", "http://", "Claude", "Messages"} {
		if bytes.Contains(response.Body, []byte(excluded)) {
			t.Errorf("unexpected panel content: %q", excluded)
		}
	}
	var wire struct {
		Result map[string]json.RawMessage `json:"result"`
	}
	if json.Unmarshal(raw, &wire) != nil || len(wire.Result) != 3 || wire.Result["StatusCode"] == nil || wire.Result["Headers"] == nil {
		t.Fatalf("incorrect HTTP field casing: %s", raw)
	}
	var encodedBody string
	if json.Unmarshal(wire.Result["Body"], &encodedBody) != nil || strings.Contains(encodedBody, "<!doctype") {
		t.Fatal("body must use the host byte-array wire encoding")
	}
}

func TestPanelRejectsOtherPathsAndMethods(t *testing.T) {
	for _, req := range []managementRequest{
		{Method: "GET", Path: "/ui"},
		{Method: "GET", Path: panelPath + "/"},
		{Method: "GET", Path: panelPath + "?token=value"},
		{Method: "GET", Path: "/v0/resource/plugins/other/ui"},
		{Method: "GET", Path: "/v0/management/config"},
		{Method: "POST", Path: panelPath},
		{Method: "HEAD", Path: panelPath},
		{},
	} {
		response := managementHandle(req)
		if response.StatusCode != 404 || string(response.Body) != "not found" {
			t.Errorf("unexpected response for %+v: %+v", req, response)
		}
	}
	raw, err := dispatch("management.handle", []byte(`invalid`))
	var envelope struct {
		OK    bool                  `json:"ok"`
		Error struct{ Code string } `json:"error"`
	}
	if err != nil || json.Unmarshal(raw, &envelope) != nil || envelope.OK || envelope.Error.Code != "plugin_error" {
		t.Fatalf("malformed request was accepted: %s, %v", raw, err)
	}
}

func TestPanelDoesNotChangeConcurrentRequests(t *testing.T) {
	clearRequests()
	defer clearRequests()
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			suffix, tier := "-fast", "priority"
			if i%2 != 0 {
				suffix, tier = "-ultrafast", "ultrafast"
			}
			r := request(fmt.Sprintf("panel-request-%d", i), "future"+suffix, "future", "/v1/responses")
			before(r, catalog("future"))
			if response := managementHandle(managementRequest{Method: "GET", Path: panelPath}); response.StatusCode != 200 {
				t.Errorf("panel GET failed for %d", i)
			}
			r.ToFormat = "codex"
			body, ok := after(r)["Body"].([]byte)
			var decoded map[string]any
			if !ok || json.Unmarshal(body, &decoded) != nil || decoded["service_tier"] != tier {
				t.Errorf("panel changed request %d: %s", i, body)
			}
			forget(r.RequestID)
		}(i)
	}
	wg.Wait()
	pending.Lock()
	defer pending.Unlock()
	if len(pending.requests) != 0 {
		t.Fatal("panel left pending requests")
	}
}

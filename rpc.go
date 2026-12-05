package main

import (
	"encoding/json"
	"strings"
	"sync"
)

const (
	pluginID      = "codex-provider-fast"
	pluginVersion = "0.2.5"
	bridgeHeader  = "X-CPA-Codex-Dynamic-Tier"
	bridgeMarker  = "ultrafast-v1"
)

// The host creates RequestID after routing. The before/after hooks use that
// host-generated ID, never headers, body fields, or client-provided markers.
type pendingRequest struct {
	requested string
	target    string
	format    string
	path      string
	tier      string
}

var pending = struct {
	sync.Mutex
	requests map[string]pendingRequest
}{requests: make(map[string]pendingRequest)}

const maxPending = 65536

type rpcEnvelope struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  any             `json:"error,omitempty"`
}

func rpcResult(value any) ([]byte, error) {
	result, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return json.Marshal(rpcEnvelope{OK: true, Result: result})
}

func rpcFailure() ([]byte, error) {
	return json.Marshal(rpcEnvelope{Error: map[string]any{"code": "plugin_error", "message": "invalid plugin request"}})
}

func registration() any {
	return map[string]any{
		"schema_version": 10,
		"metadata": map[string]string{
			"Name": pluginID, "Version": pluginVersion, "Author": "local", "GitHubRepository": "unpublished",
		},
		"capabilities": map[string]any{
			"model_router": true, "request_interceptor": true, "request_lifecycle_plugin": true,
			"management_api": true,
		},
	}
}

func dispatch(method string, raw []byte) ([]byte, error) {
	switch method {
	case "plugin.register", "plugin.reconfigure":
		if configure(raw) != nil {
			return rpcFailure()
		}
		return rpcResult(registration())
	case "management.register":
		return rpcResult(managementRegistration())
	case "management.handle":
		var req managementRequest
		if json.Unmarshal(raw, &req) != nil {
			return rpcFailure()
		}
		return rpcResult(managementHandle(req))
	case "model.route":
		var req routeRequest
		if json.Unmarshal(raw, &req) != nil {
			return rpcFailure()
		}
		return rpcResult(routeDecision(req, liveModels))
	case "request.intercept_before":
		var req interceptRequest
		if json.Unmarshal(raw, &req) != nil {
			return rpcFailure()
		}
		return rpcResult(before(req, liveModels))
	case "request.intercept_after":
		var req interceptRequest
		if json.Unmarshal(raw, &req) != nil {
			return rpcFailure()
		}
		return rpcResult(after(req))
	case "request.complete":
		var req struct{ RequestID string }
		if json.Unmarshal(raw, &req) == nil {
			forget(req.RequestID)
		}
		return rpcResult(map[string]any{})
	default:
		return json.Marshal(rpcEnvelope{Error: map[string]any{"code": "unknown_method", "message": "unsupported plugin method"}})
	}
}

type routeRequest struct {
	SourceFormat   string
	RequestedModel string
	Metadata       map[string]any
}

type interceptRequest struct {
	RequestID, RequestedModel, Model, SourceFormat, ToFormat string
	Body                                                     []byte
	Headers                                                  map[string][]string
	Metadata                                                 map[string]any
}

func liveModels() ([]byte, error) {
	return hostCall("host.auth.models", []byte(`{}`))
}

func supported(format string, metadata map[string]any) bool {
	path, _ := metadata["request_path"].(string)
	switch format {
	case "openai-response":
		return path == "/v1/responses" || path == "/v1/responses/compact"
	case "openai":
		return path == "/v1/chat/completions"
	case "claude":
		return path == "/v1/messages"
	default:
		return false
	}
}

func routeDecision(req routeRequest, models func() ([]byte, error)) map[string]any {
	if !supported(req.SourceFormat, req.Metadata) {
		return map[string]any{"Handled": false}
	}
	model, matched := resolveRequest(req.RequestedModel, models)
	if !matched {
		return map[string]any{"Handled": false}
	}
	return map[string]any{"Handled": true, "TargetKind": "provider", "Target": "codex", "TargetModel": model}
}

func unavailable() map[string]any {
	return map[string]any{
		"Terminate": true, "StatusCode": 503,
		"ResponseBody": []byte(`{"error":{"message":"dynamic fast interceptor unavailable","type":"server_error"}}`),
	}
}

func clearBridgeHeader(req interceptRequest, result map[string]any) map[string]any {
	for name := range req.Headers {
		if strings.EqualFold(name, bridgeHeader) {
			result["ClearHeaders"] = []string{bridgeHeader}
			break
		}
	}
	return result
}

func before(req interceptRequest, models func() ([]byte, error)) (result map[string]any) {
	// Never trust a client marker, including on ordinary or explicit requests.
	defer func() { result = clearBridgeHeader(req, result) }()
	if !supported(req.SourceFormat, req.Metadata) {
		return map[string]any{}
	}
	// An ordinary or explicitly registered speed request keeps its full model.
	// A dynamically routed request is normalized to the corresponding base.
	// Do not rely on any client-supplied marker.
	name, suffix := splitThinkingSuffix(req.RequestedModel)
	base, tier := splitSpeedSuffix(name)
	if base == "" || isImageFamily(base) || strings.TrimSpace(req.Model) != base+suffix {
		return map[string]any{}
	}
	model, matched := resolveRequest(req.RequestedModel, models)
	if !matched || model != base+suffix {
		// Routing may have succeeded just before a catalog failure or reload.
		// Never send the already-normalized request without its selected tier.
		return unavailable()
	}
	if tier == "ultrafast" && req.SourceFormat == "claude" && !finalizerBridge.Load() {
		return map[string]any{
			"Terminate": true, "StatusCode": 400,
			"ResponseBody": []byte(`{"error":{"message":"Codex dynamic ultrafast compatibility bridge is not enabled","type":"invalid_request_error","code":"ultrafast_bridge_disabled"}}`),
		}
	}
	if req.RequestID == "" {
		return unavailable()
	}
	path, _ := req.Metadata["request_path"].(string)
	pending.Lock()
	defer pending.Unlock()
	if previous, exists := pending.requests[req.RequestID]; exists {
		if previous.requested != req.RequestedModel || previous.target != model || previous.format != req.SourceFormat || previous.path != path || previous.tier != tier {
			return unavailable()
		}
	} else if len(pending.requests) >= maxPending {
		return unavailable()
	}
	// Completion removes the entry. Never evict an active request, since a
	// delayed retry could otherwise silently bypass priority injection.
	pending.requests[req.RequestID] = pendingRequest{requested: req.RequestedModel, target: model, format: req.SourceFormat, path: path, tier: tier}
	return map[string]any{}
}

func after(req interceptRequest) (result map[string]any) {
	defer func() { result = clearBridgeHeader(req, result) }()
	pending.Lock()
	item, ok := pending.requests[req.RequestID]
	pending.Unlock()
	if !ok || req.RequestID == "" {
		return map[string]any{}
	}
	path, _ := req.Metadata["request_path"].(string)
	if req.RequestedModel != item.requested || req.SourceFormat != item.format || path != item.path || strings.TrimSpace(req.Model) == "" || !(req.ToFormat == "codex" || (path == "/v1/responses/compact" && req.ToFormat == "openai-response")) {
		return unavailable()
	}
	// At this point CPA has resolved credential aliases and stripped prefixes;
	// req.Model is the provider-side name, not necessarily item.target. The
	// ABI does not expose an authenticated alias-to-upstream mapping here.
	// Do not change the model, headers, or any client content. CPA's provider
	// router and executor own model translation and thinking normalization.
	var body map[string]json.RawMessage
	if json.Unmarshal(req.Body, &body) != nil || body == nil {
		return unavailable()
	}
	switch item.tier {
	case "priority":
		body["service_tier"] = json.RawMessage(`"priority"`)
	case "ultrafast":
		body["service_tier"] = json.RawMessage(`"ultrafast"`)
	default:
		return unavailable()
	}
	updated, err := json.Marshal(body)
	if err != nil {
		return unavailable()
	}
	result = map[string]any{"Body": updated}
	if item.tier == "ultrafast" && item.format == "claude" {
		if !finalizerBridge.Load() {
			return unavailable()
		}
		// The final payload rule restores this tier after built-in translation.
		// Only the host RequestID/pending decision can create this marker.
		result["Headers"] = map[string][]string{bridgeHeader: {bridgeMarker}}
	}
	return result
}

func forget(id string) {
	pending.Lock()
	delete(pending.requests, id)
	pending.Unlock()
}

func clearRequests() {
	pending.Lock()
	clear(pending.requests)
	pending.Unlock()
}

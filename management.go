package main

import (
	_ "embed"
	"strings"
)

const panelPath = "/v0/resource/plugins/" + pluginID + "/ui"

//go:embed panel.html
var panelHTML string

var panelBody = []byte(strings.ReplaceAll(panelHTML, "{{VERSION}}", pluginVersion))

type managementRequest struct {
	Method string
	Path   string
}

type managementResponse struct {
	StatusCode int
	Headers    map[string][]string
	Body       []byte
}

func managementRegistration() any {
	return map[string]any{
		"resources": []map[string]string{{
			"Path": "/ui", "Menu": "Codex 动态加速", "Description": "Fast / Ultrafast 用法与协议边界",
		}},
	}
}

func managementHandle(req managementRequest) managementResponse {
	// Resource routes are public. Serve only static documentation, never host data.
	if req.Method != "GET" || req.Path != panelPath {
		return managementResponse{StatusCode: 404, Headers: map[string][]string{"Content-Type": {"text/plain; charset=utf-8"}}, Body: []byte("not found")}
	}
	return managementResponse{
		StatusCode: 200,
		Headers: map[string][]string{
			"Content-Type":            {"text/html; charset=utf-8"},
			"Cache-Control":           {"no-store"},
			"X-Content-Type-Options":  {"nosniff"},
			"Content-Security-Policy": {"default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"},
		},
		Body: panelBody,
	}
}

package main

import (
	"encoding/json"
	"testing"
)

func TestFinalizerBridgeConfiguration(t *testing.T) {
	defer finalizerBridge.Store(false)
	for _, tc := range []struct {
		name, config string
		enabled, bad bool
	}{
		{"missing", "", false, false},
		{"default off", "enabled: true\nstore:\n  version: 0.2.5\n", false, false},
		{"explicit on", "enabled: true\nultrafast_finalizer_bridge: true\n", true, false},
		{"explicit off", "ultrafast_finalizer_bridge: false\n", false, false},
		{"invalid bool", "ultrafast_finalizer_bridge: not-a-bool\n", false, true},
		{"invalid yaml", "ultrafast_finalizer_bridge: [", false, true},
		{"duplicate field", "ultrafast_finalizer_bridge: true\nultrafast_finalizer_bridge: false\n", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			finalizerBridge.Store(true)
			raw, _ := json.Marshal(map[string]any{"config_yaml": []byte(tc.config)})
			err := configure(raw)
			if (err != nil) != tc.bad || finalizerBridge.Load() != tc.enabled {
				t.Fatalf("unexpected configuration: enabled=%v, err=%v", finalizerBridge.Load(), err)
			}
		})
	}
	for _, raw := range []string{"invalid", `{"config_yaml":"not base64!"}`} {
		finalizerBridge.Store(true)
		if configure([]byte(raw)) == nil || finalizerBridge.Load() {
			t.Fatalf("invalid lifecycle request enabled bridge: %s", raw)
		}
	}
}

func TestBridgeRegisterAndReconfigure(t *testing.T) {
	defer finalizerBridge.Store(false)
	for _, method := range []string{"plugin.register", "plugin.reconfigure"} {
		raw, _ := json.Marshal(map[string]any{"config_yaml": []byte("ultrafast_finalizer_bridge: true\n")})
		out, err := dispatch(method, raw)
		var response struct {
			OK bool `json:"ok"`
		}
		if err != nil || json.Unmarshal(out, &response) != nil || !response.OK || !finalizerBridge.Load() {
			t.Fatalf("%s did not apply plugin-only configuration", method)
		}
		out, err = dispatch(method, []byte(`{}`))
		if err != nil || json.Unmarshal(out, &response) != nil || !response.OK || finalizerBridge.Load() {
			t.Fatalf("%s did not reset omitted flag", method)
		}
	}
}

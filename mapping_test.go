package main

import "testing"

func TestResolveDynamicFast(t *testing.T) {
	catalog := newModelCatalog([]modelRecord{
		{ID: "example", Provider: "codex"},
		{ID: "example-fast", Provider: "gemini"},
		{ID: "suffix-fast(high)", Provider: "gemini"},
		{ID: "example-ultrafast", Provider: "gemini"},
		{ID: "suffix-ultrafast(high)", Provider: "gemini"},
		{ID: "suffix", Provider: "codex"},
		{ID: "team/model", Provider: "codex"},
		{ID: "shared", Provider: "codex"},
		{ID: "shared", Provider: "gemini"},
		{ID: "other", Provider: "gemini"},
		{ID: "gpt-image-2", Provider: "codex"},
		{ID: "custom-image", Provider: "codex", OutputModalities: []string{"IMAGE"}},
		{ID: "mixed", Provider: "codex", OutputModalities: []string{"text", "image"}},
	})
	tests := []struct {
		name, input, want string
		ok                bool
	}{
		{"explicit fast wins", "example-fast", "", false},
		{"explicit fast plus thinking wins", "example-fast(xhigh)", "", false},
		{"explicit exact suffixed wins", "suffix-fast(high)", "", false},
		{"registered codex", "shared-fast", "shared", true},
		{"thinking preserved", "shared-fast(xhigh)", "shared(xhigh)", true},
		{"prefix and numeric suffix", "team/model-fast(8192)", "team/model(8192)", true},
		{"wrong prefix", "other/shared-fast", "", false},
		{"another provider", "other-fast", "", false},
		{"unknown", "missing-fast", "", false},
		{"image family", "gpt-image-2-fast", "", false},
		{"custom image metadata", "custom-image-fast", "", false},
		{"multimodal text", "mixed-fast", "mixed", true},
		{"not fast", "shared", "", false},
		{"empty base", "-fast", "", false},
		{"unterminated suffix", "shared-fast(xhigh", "", false},
		{"explicit ultrafast wins", "example-ultrafast", "", false},
		{"explicit ultrafast plus thinking wins", "example-ultrafast(xhigh)", "", false},
		{"explicit exact ultrafast suffixed wins", "suffix-ultrafast(high)", "", false},
		{"registered ultrafast", "shared-ultrafast", "shared", true},
		{"ultrafast thinking preserved", "shared-ultrafast(xhigh)", "shared(xhigh)", true},
		{"ultrafast prefix and numeric suffix", "team/model-ultrafast(8192)", "team/model(8192)", true},
		{"ultrafast wrong prefix", "other/shared-ultrafast", "", false},
		{"ultrafast another provider", "other-ultrafast", "", false},
		{"ultrafast unknown", "missing-ultrafast", "", false},
		{"ultrafast image family", "gpt-image-2-ultrafast", "", false},
		{"ultrafast custom image metadata", "custom-image-ultrafast", "", false},
		{"ultrafast multimodal text", "mixed-ultrafast", "mixed", true},
		{"ultrafast empty base", "-ultrafast", "", false},
		{"ultrafast unterminated suffix", "shared-ultrafast(xhigh", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := resolveDynamicFast(tc.input, catalog)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("resolveDynamicFast(%q) = (%q, %v), want (%q, %v)", tc.input, got, ok, tc.want, tc.ok)
			}
		})
	}
	for _, suffix := range []string{"-fast", "-ultrafast"} {
		if _, ok := resolveDynamicFast("shared"+suffix, newModelCatalog([]modelRecord{{ID: "shared", Provider: "gemini"}})); ok {
			t.Fatal("unregistered Codex model still resolved")
		}
	}
}

func TestSplitSpeedSuffix(t *testing.T) {
	for _, tc := range []struct{ input, base, tier string }{
		{"model-fast", "model", "priority"},
		{"team/model-ultrafast", "team/model", "ultrafast"},
		{" model-ultrafast ", "model", "ultrafast"},
		{"model-fast-ultrafast", "model-fast", "ultrafast"},
		{"model-ultrafast-fast", "model-ultrafast", "priority"},
		{"model", "", ""},
		{"-fast", "", ""},
		{"-ultrafast", "", ""},
		{"model-ultrafast-extra", "", ""},
	} {
		base, tier := splitSpeedSuffix(tc.input)
		if base != tc.base || tier != tc.tier {
			t.Errorf("splitSpeedSuffix(%q) = %q, %q; want %q, %q", tc.input, base, tier, tc.base, tc.tier)
		}
	}
}

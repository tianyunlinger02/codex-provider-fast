package main

import "testing"

func TestDecodeModelCatalog(t *testing.T) {
	response := []byte(`{"ok":true,"result":{"credentials":[{"id":"do-not-log","auth_index":"do-not-log","provider":"codex","models":["team/new-model","gpt-image-2"]},{"provider":"gemini","models":["explicit-fast"]}]}}`)
	catalog, err := decodeModelCatalog(response)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := resolveDynamicFast("team/new-model-fast(xhigh)", catalog); !ok || got != "team/new-model(xhigh)" {
		t.Fatalf("fresh registry model did not resolve: %q, %v", got, ok)
	}
	if _, ok := resolveDynamicFast("gpt-image-2-fast", catalog); ok {
		t.Fatal("built-in image model was accepted")
	}
	if !catalog.has("explicit-fast") {
		t.Fatal("registered model from another provider was lost")
	}
}

func TestDecodeModelCatalogRejectsMalformed(t *testing.T) {
	for _, response := range []string{
		`not json`, `{"ok":false}`, `{"ok":true}`, `{"ok":true,"result":{}}`,
		`{"ok":true,"result":{"credentials":[{"models":["model"]}]}}`,
		`{"ok":true,"result":{"credentials":[{"provider":"codex","models":[""]}]}}`,
	} {
		if _, err := decodeModelCatalog([]byte(response)); err == nil {
			t.Fatalf("accepted invalid catalog: %s", response)
		}
	}
}

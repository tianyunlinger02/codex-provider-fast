package main

import "strings"

// modelRecord represents a model currently registered for one provider.
type modelRecord struct {
	ID               string
	Provider         string
	Type             string
	OutputModalities []string
}

// modelCatalog is a per-request snapshot, not a generated set of Fast aliases.
type modelCatalog map[string][]modelRecord

func newModelCatalog(records []modelRecord) modelCatalog {
	catalog := make(modelCatalog, len(records))
	for _, record := range records {
		key := strings.ToLower(strings.TrimSpace(record.ID))
		if key != "" {
			catalog[key] = append(catalog[key], record)
		}
	}
	return catalog
}

func (catalog modelCatalog) has(model string) bool {
	return len(catalog[strings.ToLower(model)]) != 0
}

// splitSpeedSuffix removes one supported speed suffix from a model name.
func splitSpeedSuffix(name string) (base, tier string) {
	name = strings.TrimSpace(name)
	switch {
	case strings.HasSuffix(name, "-ultrafast"):
		base, tier = strings.TrimSuffix(name, "-ultrafast"), "ultrafast"
	case strings.HasSuffix(name, "-fast"):
		base, tier = strings.TrimSuffix(name, "-fast"), "priority"
	}
	if base == "" {
		return "", ""
	}
	return base, tier
}

// resolveDynamicFast returns a Codex model only when the requested speed name
// is not already registered and the base model is registered for Codex.
func resolveDynamicFast(requested string, catalog modelCatalog) (string, bool) {
	name, suffix := splitThinkingSuffix(requested)
	base, _ := splitSpeedSuffix(name)
	if base == "" || catalog.has(strings.TrimSpace(name)) || catalog.has(requested) || isImageFamily(base) {
		return "", false
	}
	for _, record := range catalog[strings.ToLower(base)] {
		if strings.EqualFold(record.Provider, "codex") && isTextModel(record) {
			return base + suffix, true
		}
	}
	return "", false
}

// splitThinkingSuffix follows CPA's last-parenthesis parsing convention.
func splitThinkingSuffix(model string) (string, string) {
	if strings.HasSuffix(model, ")") {
		if i := strings.LastIndexByte(model, '('); i >= 0 {
			return model[:i], model[i:]
		}
	}
	return model, ""
}

func isImageFamily(model string) bool {
	if i := strings.LastIndexByte(model, '/'); i >= 0 {
		model = model[i+1:]
	}
	return strings.HasPrefix(strings.ToLower(model), "gpt-image-")
}

func isTextModel(model modelRecord) bool {
	if isImageFamily(model.ID) || strings.Contains(strings.ToLower(model.Type), "image") {
		return false
	}
	if len(model.OutputModalities) == 0 {
		return true
	}
	for _, modality := range model.OutputModalities {
		if strings.EqualFold(modality, "text") {
			return true
		}
	}
	return false
}

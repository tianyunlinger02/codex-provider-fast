package main

// resolveRequest consults the live host catalog only for candidate speed names.
// A host error or malformed response fails closed and preserves normal routing.
func resolveRequest(requested string, models func() ([]byte, error)) (string, bool) {
	name, _ := splitThinkingSuffix(requested)
	if base, _ := splitSpeedSuffix(name); base == "" {
		return "", false
	}
	response, err := models()
	if err != nil {
		return "", false
	}
	catalog, err := decodeModelCatalog(response)
	if err != nil {
		return "", false
	}
	return resolveDynamicFast(requested, catalog)
}

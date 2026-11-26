package main

import (
	"encoding/json"
	"errors"
	"strings"
)

// decodeModelCatalog deliberately ignores credential IDs and indexes. Those
// fields can contain identifying information and must never be logged.
func decodeModelCatalog(response []byte) (modelCatalog, error) {
	var envelope struct {
		OK     bool `json:"ok"`
		Result *struct {
			Credentials *[]struct {
				Provider string   `json:"provider"`
				Models   []string `json:"models"`
			} `json:"credentials"`
		} `json:"result"`
	}
	if err := json.Unmarshal(response, &envelope); err != nil || !envelope.OK || envelope.Result == nil || envelope.Result.Credentials == nil {
		return nil, errors.New("host model catalog unavailable")
	}
	var records []modelRecord
	for _, credential := range *envelope.Result.Credentials {
		if len(credential.Models) > 0 && strings.TrimSpace(credential.Provider) == "" {
			return nil, errors.New("host model catalog missing provider")
		}
		for _, model := range credential.Models {
			if strings.TrimSpace(model) == "" {
				return nil, errors.New("host model catalog contains empty model")
			}
			records = append(records, modelRecord{ID: model, Provider: credential.Provider})
		}
	}
	return newModelCatalog(records), nil
}

package main

import (
	"encoding/json"
	"sync/atomic"

	"gopkg.in/yaml.v3"
)

var finalizerBridge atomic.Bool

func configure(raw []byte) error {
	var lifecycle struct {
		ConfigYAML []byte `json:"config_yaml"`
	}
	var config struct {
		FinalizerBridge bool `yaml:"ultrafast_finalizer_bridge"`
	}
	if err := json.Unmarshal(raw, &lifecycle); err != nil {
		finalizerBridge.Store(false)
		return err
	}
	if err := yaml.Unmarshal(lifecycle.ConfigYAML, &config); err != nil {
		finalizerBridge.Store(false)
		return err
	}
	finalizerBridge.Store(config.FinalizerBridge)
	return nil
}

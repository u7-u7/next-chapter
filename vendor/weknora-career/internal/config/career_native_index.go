package config

import (
	"os"
	"strconv"
)

type CareerNativeIndexConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
}

func (c *CareerNativeIndexConfig) PrivateNativeIndex() bool {
	if raw, ok := os.LookupEnv("CAREER_NATIVE_INDEX_ENABLED"); ok {
		enabled, e := strconv.ParseBool(raw)
		return e == nil && enabled
	}
	return c != nil && c.Enabled
}

package mcp

import (
	"github.com/greencoda/confiq"

	"github.com/greencoda/pkg/util/config"
)

type Config struct {
	ServerName    string `cfg:"serverName,default=mcp-postgres"`
	ServerVersion string `cfg:"serverVersion,default=1.0.0"`
	Stateless     bool   `cfg:"stateless,default=true"`
}

func NewConfig(configSet *confiq.ConfigSet) (*Config, error) {
	return config.LoadConfigFromSetWithPrefix[Config](configSet, "mcp")
}

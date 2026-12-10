// Package loader reads the YAML config file and resolves environment variable references in it.
package loader

import (
	"errors"
	"fmt"
	"os"
	"regexp"

	"github.com/greencoda/confiq"

	yaml_loader "github.com/greencoda/confiq/loaders/yaml"
	config_util "github.com/greencoda/pkg/util/config"
)

// envReference matches ${VAR} and ${VAR:default}.
var envReference = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::([^}]*))?\}`)

// LoadConfigYAML loads the YAML config file and expands ${VAR} / ${VAR:default} references in
// string values against the environment, so a mounted config file can take secrets from the environment
// (for example password: "${DB_PASSWORD}") instead of holding them.
//
// Expansion happens after YAML parsing, so secret values containing quotes, colons or '#' cannot
// break the document structure.
func LoadConfigYAML(configFilename config_util.ConfigFilename) (*confiq.ConfigSet, error) {
	container := yaml_loader.Load().FromFile(string(configFilename))
	if errs := container.Errors(); len(errs) > 0 {
		return nil, fmt.Errorf("cannot load config file %q: %w", configFilename, errors.Join(errs...))
	}

	values := container.Get()
	for i, value := range values {
		values[i] = expand(value)
	}

	configSet := confiq.New()
	if err := configSet.LoadRawValue(values); err != nil {
		return nil, fmt.Errorf("cannot load config file %q: %w", configFilename, err)
	}

	return configSet, nil
}

func expand(value any) any {
	switch v := value.(type) {
	case string:
		return ExpandString(v)
	case map[string]any:
		for key, element := range v {
			v[key] = expand(element)
		}

		return v
	case []any:
		for i, element := range v {
			v[i] = expand(element)
		}

		return v
	default:
		return value
	}
}

// ExpandString replaces ${VAR} with the value of the environment variable VAR, and ${VAR:default}
// with default when VAR is unset. A variable that is set to an empty string expands to the empty
// string.
func ExpandString(value string) string {
	return envReference.ReplaceAllStringFunc(value, func(match string) string {
		groups := envReference.FindStringSubmatch(match)
		if envValue, ok := os.LookupEnv(groups[1]); ok {
			return envValue
		}

		return groups[2]
	})
}

package config

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"reflect"

	"github.com/spf13/afero"
	"github.com/spf13/pflag"
	"gopkg.in/yaml.v3"
)

var defaultConfigFiles = []string{".uncors.yaml", ".uncors.yml"}

type UncorsConfig struct {
	Mappings Mappings  `yaml:"mappings"`
	Proxy    string    `yaml:"proxy"`
	Config   AppConfig `yaml:"config"`
}

type AppConfig struct {
	Cache CacheConfig `yaml:"cache"`
}

func readYAMLFile(fs afero.Fs, cfg *UncorsConfig, path string) error {
	file, err := fs.Open(path)
	if err != nil {
		return fmt.Errorf("failed to read config file '%s': %w", path, err)
	}

	defer file.Close()

	var document yaml.Node

	err = yaml.NewDecoder(file).Decode(&document)
	if errors.Is(err, io.EOF) {
		return nil
	}

	if err == nil {
		err = checkKnownFields("", &document, reflect.TypeFor[UncorsConfig]())
	}

	if err == nil {
		err = document.Decode(cfg)
	}

	if err != nil {
		return fmt.Errorf("failed to parse config file '%s': %w", path, err)
	}

	return nil
}

func applyFlagOverrides(cfg *UncorsConfig, flags *pflag.FlagSet) error {
	if flags.Changed("proxy") {
		cfg.Proxy, _ = flags.GetString("proxy")
	}

	from, _ := flags.GetStringSlice("from")
	to, _ := flags.GetStringSlice("to")

	return mergeURLMappings(cfg, from, to)
}

func (cfg *UncorsConfig) Validate(fs afero.Fs) error {
	if len(cfg.Mappings) == 0 {
		return &ValidationError{"mappings must not be empty"}
	}

	var errs []error

	for i, mapping := range cfg.Mappings {
		errs = append(errs, mapping.Validate(joinPath("mappings", index(i)), fs))
	}

	errs = append(errs, validateUniqueHARFiles(cfg.Mappings))
	errs = append(errs, validateListeners(cfg.Mappings))
	errs = append(errs, validateListenAddress())

	errs = append(errs, ValidateProxy("proxy", cfg.Proxy))
	errs = append(errs, cfg.Config.Cache.Validate("config.cache"))

	return errors.Join(errs...)
}

func ValidateProxy(field, value string) error {
	if value == "" {
		return nil
	}

	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return &ValidationError{fmt.Sprintf("%s is not a valid URL", field)}
	}

	return nil
}

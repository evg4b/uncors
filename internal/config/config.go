package config

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"reflect"

	"github.com/evg4b/uncors/internal/telemetry"
	"github.com/spf13/afero"
	"github.com/spf13/pflag"
	"go.opentelemetry.io/otel/attribute"
	"gopkg.in/yaml.v3"
)

var ErrVersionRequested = errors.New("version requested")

var defaultConfigFiles = []string{".uncors.yaml", ".uncors.yml"}

type UncorsConfig struct {
	Mappings    Mappings  `yaml:"mappings"`
	Proxy       string    `yaml:"proxy"`
	Config      AppConfig `yaml:"config"`
	Interactive bool      `yaml:"-"`
}

type AppConfig struct {
	Cache CacheConfig `yaml:"cache"`
}

type Usage = func(flags *pflag.FlagSet)

func LoadConfiguration(ctx context.Context, fs afero.Fs, usage Usage, args []string) (*UncorsConfig, string, error) {
	_, span := telemetry.Start(ctx, "config.load")
	defer span.End()

	cfg, configPath, err := loadConfiguration(fs, usage, args)
	if configPath != "" {
		span.SetAttributes(attribute.String("uncors.config.path", configPath))
	}

	if !errors.Is(err, ErrVersionRequested) && !errors.Is(err, pflag.ErrHelp) {
		telemetry.Fail(span, err)
	}

	return cfg, configPath, err
}

func loadConfiguration(fs afero.Fs, usage Usage, args []string) (*UncorsConfig, string, error) {
	flags := defineFlags(usage)

	err := flags.Parse(args)
	if err != nil {
		return nil, "", fmt.Errorf("failed parsing flags: %w", err)
	}

	if printVersion, _ := flags.GetBool("version"); printVersion {
		return nil, "", ErrVersionRequested
	}

	cfg := defaultConfig()

	configPath, _ := flags.GetString("config")
	if !flags.Changed("config") {
		configPath = findDefaultConfig(fs)
	}

	if configPath != "" {
		err = readYAMLFile(fs, cfg, configPath)
		if err != nil {
			return nil, "", err
		}
	}

	err = applyFlagOverrides(cfg, flags)
	if err != nil {
		return nil, "", err
	}

	cfg.Mappings = NormalizeMappings(cfg.Mappings)

	err = cfg.Validate(fs)
	if err != nil {
		return nil, "", err
	}

	return cfg, configPath, nil
}

func findDefaultConfig(fs afero.Fs) string {
	for _, name := range defaultConfigFiles {
		info, err := fs.Stat(name)
		if err == nil && !info.IsDir() {
			return name
		}
	}

	return ""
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

	if flags.Changed("interactive") {
		cfg.Interactive, _ = flags.GetBool("interactive")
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

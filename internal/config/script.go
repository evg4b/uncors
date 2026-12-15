package config

import (
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/spf13/afero"
	"gopkg.in/yaml.v3"
)

type ScriptSource interface {
	fmt.Stringer
	Load(fs afero.Fs) (string, error)
	validate(field string, fs afero.Fs) error
	toYAML(raw *scriptYAML)
}

type InlineScript string

func (s InlineScript) Load(afero.Fs) (string, error) {
	return string(s), nil
}

func (s InlineScript) String() string {
	return "inline"
}

func (s InlineScript) validate(string, afero.Fs) error {
	return nil
}

func (s InlineScript) toYAML(raw *scriptYAML) {
	raw.Script = string(s)
}

type ScriptFile string

func (f ScriptFile) Load(fs afero.Fs) (string, error) {
	content, err := afero.ReadFile(fs, string(f))

	return string(content), err
}

func (f ScriptFile) String() string {
	return "file: " + string(f)
}

func (f ScriptFile) validate(field string, fs afero.Fs) error {
	return ValidateFile(joinPath(field, "file"), string(f), fs)
}

func (f ScriptFile) toYAML(raw *scriptYAML) {
	raw.File = string(f)
}

type Script struct {
	Matcher RequestMatcher
	Script  ScriptSource
	Config  ScriptConfig
}

type ScriptConfig struct {
	Timeout     time.Duration `yaml:"timeout"`
	MaxBodySize int64         `yaml:"max-body-size"`
}

type scriptYAML struct {
	Matcher RequestMatcher `yaml:",inline"`
	Config  ScriptConfig   `yaml:"config,omitempty"`
	Script  string         `yaml:"script,omitempty"`
	File    string         `yaml:"file,omitempty"`
}

func (s *Script) UnmarshalYAML(node *yaml.Node) error {
	var raw scriptYAML

	err := node.Decode(&raw)
	if err != nil {
		return err
	}

	*s = Script{
		Matcher: raw.Matcher,
		Config:  raw.Config,
	}

	switch {
	case raw.Script != "" && raw.File != "":
		return &ValidationError{
			fmt.Sprintf("only one of 'script' or 'file' can be provided (line %d)", node.Line),
		}
	case raw.Script != "":
		s.Script = InlineScript(raw.Script)
	case raw.File != "":
		s.Script = ScriptFile(raw.File)
	}

	return nil
}

func (s Script) MarshalYAML() (any, error) {
	raw := scriptYAML{
		Matcher: s.Matcher,
		Config:  s.Config,
	}
	if s.Script != nil {
		s.Script.toYAML(&raw)
	}

	return raw, nil
}

func (s *Script) String() string {
	method := "*"
	if s.Matcher.Method != "" {
		method = s.Matcher.Method
	}

	return fmt.Sprintf("[%s script:%s] %s", method, s.Script, s.Matcher.Path)
}

type Scripts []Script

func (s *Script) Validate(field string, fs afero.Fs) error {
	var errs []error

	errs = append(errs, s.Matcher.Validate(field))
	errs = append(errs, ValidateDuration(joinPath(field, "config", "timeout"), s.Config.Timeout, true))

	if s.Config.MaxBodySize < 0 {
		msg := fmt.Sprintf("%s must be greater than or equal to 0", joinPath(field, "config", "max-body-size"))
		errs = append(errs, &ValidationError{msg})
	}

	if s.Script == nil {
		const neitherMsg = ": either 'script' or 'file' must be provided"

		errs = append(errs, &ValidationError{joinPath(field, "script") + neitherMsg})
		errs = append(errs, &ValidationError{joinPath(field, "file") + neitherMsg})
	} else {
		errs = append(errs, s.Script.validate(field, fs))
	}

	return errors.Join(errs...)
}

func (s *Script) checkKnownFields(field string, node *yaml.Node) error {
	return expectKind(field, node, yaml.MappingNode, checkStructFields(field, node, reflect.TypeFor[scriptYAML]()))
}

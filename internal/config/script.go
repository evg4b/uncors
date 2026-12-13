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
	Load(fs afero.Fs) (string, error)
}

type InlineScript string

func (s InlineScript) Load(afero.Fs) (string, error) {
	return string(s), nil
}

type ScriptFile string

func (f ScriptFile) Load(fs afero.Fs) (string, error) {
	content, err := afero.ReadFile(fs, string(f))

	return string(content), err
}

type Script struct {
	Matcher     RequestMatcher
	Script      ScriptSource
	Timeout     time.Duration
	MaxBodySize int64
}

type scriptYAML struct {
	Matcher     RequestMatcher `yaml:",inline"`
	Script      string         `yaml:"script"`
	File        string         `yaml:"file"`
	Timeout     time.Duration  `yaml:"timeout"`
	MaxBodySize int64          `yaml:"max-body-size"`
}

func (s *Script) UnmarshalYAML(node *yaml.Node) error {
	var raw scriptYAML

	err := node.Decode(&raw)
	if err != nil {
		return err
	}

	*s = Script{Matcher: raw.Matcher, Timeout: raw.Timeout, MaxBodySize: raw.MaxBodySize}

	switch {
	case raw.Script != "" && raw.File != "":
		return &ValidationError{fmt.Sprintf("only one of 'script' or 'file' can be provided (line %d)", node.Line)}
	case raw.Script != "":
		s.Script = InlineScript(raw.Script)
	case raw.File != "":
		s.Script = ScriptFile(raw.File)
	}

	return nil
}

func (s Script) MarshalYAML() (any, error) {
	raw := scriptYAML{Matcher: s.Matcher, Timeout: s.Timeout, MaxBodySize: s.MaxBodySize}

	switch source := s.Script.(type) {
	case InlineScript:
		raw.Script = string(source)
	case ScriptFile:
		raw.File = string(source)
	}

	return raw, nil
}

func (s *Script) checkKnownFields(field string, node *yaml.Node) error {
	return expectKind(field, node, yaml.MappingNode, checkStructFields(field, node, reflect.TypeFor[scriptYAML]()))
}

func (s *Script) String() string {
	method := "*"
	if s.Matcher.Method != "" {
		method = s.Matcher.Method
	}

	scriptType := "inline"
	if file, ok := s.Script.(ScriptFile); ok {
		scriptType = "file: " + string(file)
	}

	return fmt.Sprintf("[%s script:%s] %s", method, scriptType, s.Matcher.Path)
}

type Scripts []Script

func (s *Script) Validate(field string, fs afero.Fs) error {
	var errs []error

	errs = append(errs, s.Matcher.Validate(field))
	errs = append(errs, ValidateDuration(joinPath(field, "timeout"), s.Timeout, true))

	if s.MaxBodySize < 0 {
		msg := fmt.Sprintf("%s must be greater than or equal to 0", joinPath(field, "max-body-size"))
		errs = append(errs, &ValidationError{msg})
	}

	switch source := s.Script.(type) {
	case nil:
		const neitherMsg = ": either 'script' or 'file' must be provided"

		errs = append(errs, &ValidationError{joinPath(field, "script") + neitherMsg})
		errs = append(errs, &ValidationError{joinPath(field, "file") + neitherMsg})
	case ScriptFile:
		errs = append(errs, ValidateFile(joinPath(field, "file"), string(source), fs))
	}

	return errors.Join(errs...)
}

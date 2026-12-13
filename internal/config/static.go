package config

import (
	"errors"
	"fmt"
	"path"
	"reflect"

	"github.com/spf13/afero"
	"gopkg.in/yaml.v3"
)

type Static struct {
	Path  string `yaml:"path"`
	Dir   string `yaml:"dir"`
	Index string `yaml:"index"`
}

func (s *Static) String() string {
	return fmt.Sprintf("%s => %s", s.Path, s.Dir)
}

type Statics []Static

type staticsAlias Statics

type staticMapEntry struct {
	Dir   string `yaml:"dir"`
	Index string `yaml:"index"`
}

func (s *Statics) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(value.Content); i += 2 {
			dirPath := value.Content[i].Value
			valNode := value.Content[i+1]

			var staticDir Static

			if valNode.Kind == yaml.ScalarNode {
				staticDir = Static{
					Path: dirPath,
					Dir:  valNode.Value,
				}
			} else {
				err := valNode.Decode(&staticDir)
				if err != nil {
					return err
				}

				staticDir.Path = dirPath
			}

			*s = append(*s, staticDir)
		}

		return nil
	}

	return value.Decode((*staticsAlias)(s))
}

func (s *Statics) checkKnownFields(field string, node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return checkSequenceItems(field, node, reflect.TypeFor[Static]())
	}

	var errs []error

	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if value.Kind == yaml.ScalarNode {
			continue
		}

		errs = append(errs, checkKnownFields(joinPath(field, key.Value), value, reflect.TypeFor[staticMapEntry]()))
	}

	return errors.Join(errs...)
}

func (s *Static) Validate(field string, fs afero.Fs) error {
	var errs []error

	errs = append(errs, ValidatePath(joinPath(field, "path"), s.Path, false))
	errs = append(errs, ValidateDirectory(joinPath(field, "dir"), s.Dir, fs))

	if s.Index != "" {
		errs = append(errs, ValidateFile(joinPath(field, "index"), path.Join(s.Dir, s.Index), fs))
	}

	return errors.Join(errs...)
}

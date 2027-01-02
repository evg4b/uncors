package config

import (
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/evg4b/uncors/pkg/urlt"
	"github.com/spf13/afero"
)

const maxHostLength = 255

func ValidateHost(field string, value urlt.Host) error {
	if value.Hostname == "" {
		return &ValidationError{field + " must not be empty"}
	}

	if len(value.Hostname) > maxHostLength {
		return &ValidationError{
			fmt.Sprintf("%s must not be longer than 255 characters, but got %d", field, len(value.Hostname)),
		}
	}

	if value.Scheme != httpScheme && value.Scheme != httpsScheme && value.Scheme != "" {
		return &ValidationError{field + " scheme must be http or https"}
	}

	return nil
}

func ValidatePath(field, value string, relative bool) error {
	if value == "" {
		return &ValidationError{field + " must not be empty"}
	}

	if !relative && !strings.HasPrefix(value, "/") {
		return &ValidationError{field + " must be absolute and start with /"}
	}

	uri, err := urlt.Parse("http://localhost/" + strings.TrimPrefix(value, "/"))
	if err != nil {
		return &ValidationError{field + " is not a valid path"}
	}

	if uri.RawQuery != "" {
		return &ValidationError{field + " must not contain a query"}
	}

	return nil
}

func ValidateFile(field, value string, fs afero.Fs) error {
	stat, err := fs.Stat(value)
	if err != nil {
		switch {
		case os.IsNotExist(err):
			return &ValidationError{fmt.Sprintf("%s %s does not exist", field, value)}
		case os.IsPermission(err):
			return &ValidationError{fmt.Sprintf("%s %s is not accessible", field, value)}
		default:
			return &ValidationError{fmt.Sprintf("%s %s is not a file", field, value)}
		}
	}

	if stat.IsDir() {
		return &ValidationError{fmt.Sprintf("%s %s is a directory", field, value)}
	}

	return nil
}

func ValidateDirectory(field, value string, fs afero.Fs) error {
	if value == "" {
		return &ValidationError{field + " must not be empty"}
	}

	stat, err := fs.Stat(value)
	if err != nil {
		switch {
		case os.IsNotExist(err):
			return &ValidationError{field + " directory does not exist"}
		case os.IsPermission(err):
			return &ValidationError{field + " directory is not accessible"}
		default:
			return &ValidationError{field + " is not a directory"}
		}
	}

	if !stat.IsDir() {
		return &ValidationError{field + " is not a directory"}
	}

	return nil
}

func ValidateStatus(field string, value int) error {
	if value < 200 || value > 599 {
		return &ValidationError{field + " must be in range 200-599"}
	}

	return nil
}

func ValidateDuration(field string, value time.Duration, allowZero bool) error {
	if allowZero {
		if value < 0 {
			return &ValidationError{field + " must be greater than or equal to 0"}
		}
	} else {
		if value <= 0 {
			return &ValidationError{field + " must be greater than 0"}
		}
	}

	return nil
}

var allowedMethods = []string{
	http.MethodGet,
	http.MethodHead,
	http.MethodPost,
	http.MethodPut,
	http.MethodPatch,
	http.MethodDelete,
	http.MethodConnect,
	http.MethodOptions,
	http.MethodTrace,
}

func ValidateMethod(field, value string, allowEmpty bool) error {
	if allowEmpty && value == "" {
		return nil
	}

	if !slices.Contains(allowedMethods, value) {
		return &ValidationError{fmt.Sprintf("%s must be one of %s", field, strings.Join(allowedMethods, ", "))}
	}

	return nil
}

func ValidateGlobPattern(field, value string) error {
	if !doublestar.ValidatePathPattern(value) {
		return &ValidationError{field + " is not a valid glob pattern"}
	}

	return nil
}

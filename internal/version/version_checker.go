package version

import (
	"github.com/evg4b/uncors/internal/contracts"
	"github.com/hashicorp/go-version"
)

//go:generate go tool options-gen -from-struct=Checker -out-setter-name=Option
type Checker struct {
	http           contracts.HTTPClient `option:"name=HTTPClient"`
	currentVersion string
}

func (checker *Checker) Current() string {
	current, err := version.NewVersion(checker.currentVersion)
	if err != nil {
		return ""
	}

	return current.String()
}

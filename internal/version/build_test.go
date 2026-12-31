package version_test

import (
	"runtime"
	"testing"

	"github.com/evg4b/uncors/internal/version"
	"github.com/stretchr/testify/assert"
)

const revision = "0123456789abcdef0123456789abcdef01234567"

func TestBuild(t *testing.T) {
	tests := []struct {
		name    string
		build   version.Build
		version string
		commit  string
	}{
		{
			name: "release build",
			build: version.Build{
				Release:  "v1.2.3",
				Revision: revision,
			},
			version: "v1.2.3",
			commit:  revision,
		},
		{
			name:    "clean build without a release version",
			build:   version.Build{Revision: revision},
			version: "0123456",
			commit:  revision,
		},
		{
			name: "dirty build without a release version",
			build: version.Build{
				Revision: revision,
				Modified: true,
			},
			version: "0123456-dirty",
			commit:  revision + "-dirty",
		},
		{
			name:    "build without vcs information",
			version: "dev",
			commit:  "unknown",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.version, testCase.build.Version())
			assert.Equal(t, testCase.commit, testCase.build.Commit())
		})
	}
}

func TestBuildString(t *testing.T) {
	build := version.Build{
		Release:   "v1.2.3",
		GoVersion: "go1.99.0",
		Revision:  revision,
		Modified:  true,
	}

	assert.Equal(t, "version: v1.2.3\ngo:      go1.99.0\ncommit:  "+revision+"-dirty\n", build.String())
}

func TestInitializeVersion(t *testing.T) {
	version.InitializeVersion("v1.2.3")

	assert.Equal(t, "v1.2.3", version.Version)
	assert.Contains(t, version.VersionDetailed, "version: v1.2.3\ngo:      "+runtime.Version()+"\n")
}

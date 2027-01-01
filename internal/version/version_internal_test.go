package version

import (
	"runtime"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"
)

const revision = "0123456789abcdef0123456789abcdef01234567"

func buildInfo(revision, modified string) *debug.BuildInfo {
	return &debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: revision},
		{Key: "vcs.modified", Value: modified},
	}}
}

func TestDescribe(t *testing.T) {
	tests := []struct {
		name    string
		release string
		info    *debug.BuildInfo
		version string
		commit  string
	}{
		{
			name:    "release build",
			release: "v1.2.3",
			info:    buildInfo(revision, "false"),
			version: "v1.2.3",
			commit:  revision,
		},
		{
			name:    "dirty release build",
			release: "v1.2.3",
			info:    buildInfo(revision, "true"),
			version: "v1.2.3",
			commit:  revision + "-dirty",
		},
		{
			name:    "clean build without a release version",
			info:    buildInfo(revision, "false"),
			version: "0123456",
			commit:  revision,
		},
		{
			name:    "dirty build without a release version",
			info:    buildInfo(revision, "true"),
			version: "0123456-dirty",
			commit:  revision + "-dirty",
		},
		{
			name:    "revision shorter than the short form",
			info:    buildInfo("0123", "false"),
			version: "0123",
			commit:  "0123",
		},
		{
			name:    "build without vcs information",
			info:    &debug.BuildInfo{},
			version: "dev",
			commit:  "unknown",
		},
		{
			name:    "build without build information",
			version: "dev",
			commit:  "unknown",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			short, detailed := describe(testCase.release, testCase.info)

			assert.Equal(t, testCase.version, short)
			assert.Equal(t,
				"version: "+testCase.version+"\ngo:      "+runtime.Version()+"\ncommit:  "+testCase.commit+"\n",
				detailed,
			)
		})
	}
}

func TestInitializeVersion(t *testing.T) {
	InitializeVersion("v1.2.3")

	assert.Equal(t, "v1.2.3", Version)
	assert.Contains(t, VersionDetailed, "version: v1.2.3\ngo:      "+runtime.Version()+"\n")
}

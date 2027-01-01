package version

import (
	"runtime"
	"runtime/debug"
)

const shortRevisionLength = 7

var (
	Version         string
	VersionDetailed string
)

func InitializeVersion(injectedVersion string) {
	info, _ := debug.ReadBuildInfo()
	Version, VersionDetailed = describe(injectedVersion, info)
}

func describe(release string, info *debug.BuildInfo) (string, string) {
	var revision, suffix string

	if info != nil {
		for _, setting := range info.Settings {
			switch {
			case setting.Key == "vcs.revision":
				revision = setting.Value
			case setting.Key == "vcs.modified" && setting.Value == "true":
				suffix = "-dirty"
			}
		}
	}

	short, commit := "dev", "unknown"
	if revision != "" {
		short = revision[:min(len(revision), shortRevisionLength)] + suffix
		commit = revision + suffix
	}

	if release != "" {
		short = release
	}

	return short, "version: " + short + "\ngo:      " + runtime.Version() + "\ncommit:  " + commit + "\n"
}

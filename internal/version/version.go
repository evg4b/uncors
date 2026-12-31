package version

var Version string

func InitializeVersion(injectedVersion string) {
	build := ReadBuild(injectedVersion)
	Version = build.Version()
}

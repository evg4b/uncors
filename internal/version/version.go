package version

var (
	Version         string
	VersionDetailed string
)

func InitializeVersion(injectedVersion string) {
	build := readBuild(injectedVersion)
	Version = build.Version()
	VersionDetailed = build.String()
}

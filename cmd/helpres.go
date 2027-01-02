package cmd

import "github.com/spf13/pflag"

func getBool(flags *pflag.FlagSet, property string) bool {
	value, err := flags.GetBool(property)
	if err != nil {
		panic(err)
	}

	return value
}

func getString(flags *pflag.FlagSet, property string) string {
	value, err := flags.GetString(property)
	if err != nil {
		panic(err)
	}

	return value
}

func getStringSlice(flags *pflag.FlagSet, property string) []string {
	value, err := flags.GetStringSlice(property)
	if err != nil {
		panic(err)
	}

	return value
}

func getInt(flags *pflag.FlagSet, property string) int {
	value, err := flags.GetInt(property)
	if err != nil {
		panic(err)
	}

	return value
}

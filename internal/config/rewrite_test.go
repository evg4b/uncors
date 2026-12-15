package config_test

import (
	"testing"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	fromPath = "/from/path"
	toPath   = "/to/path"
)

func TestRewritingOptionValidatorIsValidNoError(t *testing.T) {
	tests := []struct {
		name  string
		value config.Rewrite
	}{
		{
			name: "valid paths and host",
			value: config.Rewrite{
				From: fromPath,
				To:   toPath,
				Host: hosts.Github.Host(),
			},
		},
		{
			name: "no host",
			value: config.Rewrite{
				From: fromPath,
				To:   toPath,
			},
		},
		{
			name: "relative from path",
			value: config.Rewrite{
				From: "../relative/from/path",
				To:   toPath,
				Host: hosts.Github.Host(),
			},
		},
		{
			name: "relative to path",
			value: config.Rewrite{
				From: fromPath,
				To:   "../relative/to/path",
				Host: hosts.Github.Host(),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NoError(t, tt.value.Validate("testField"))
		})
	}
}

func TestRewritingOptionValidatorIsValidWithError(t *testing.T) {
	tests := []struct {
		name  string
		value config.Rewrite
		error string
	}{
		{
			name: "invalid from path",
			value: config.Rewrite{
				From: "",
				To:   toPath,
				Host: hosts.Github.Host(),
			},
			error: "testField.from must not be empty",
		},
		{
			name: "invalid to path",
			value: config.Rewrite{
				From: fromPath,
				To:   "",
				Host: hosts.Github.Host(),
			},
			error: "testField.to must not be empty",
		},
		{
			name: "invalid host scheme",
			value: config.Rewrite{
				From: fromPath,
				To:   toPath,
				Host: hosts.Github.Scheme("ftp"),
			},
			error: "testField.host scheme must be http or https",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			require.EqualError(t, testCase.value.Validate("testField"), testCase.error)
		})
	}
}

package helpers_test

import (
	"testing"

	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/testing/testconstants"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type myService struct {
	service string
}

func TestApplyOptions(t *testing.T) {
	t.Run("ApplyOptions sets service value", func(t *testing.T) {
		const testValue = "TestValue"

		service := &myService{}
		options := []func(*myService){
			func(s *myService) {
				s.service = testValue
			},
		}

		result := helpers.ApplyOptions(service, options)

		assert.Equal(t, service, result, "The same service should be returned")
		assert.Equal(t, testValue, result.service, "Service option should be applied")
	})

	t.Run("ApplyOptions handles empty options", func(t *testing.T) {
		service := &myService{}

		result := helpers.ApplyOptions(service, []func(*myService){})

		assert.Equal(t, service, result, "The same service should be returned")
		assert.Empty(t, result.service, "Service value should not be applied")
	})
}

func TestApplyOptionsWithError(t *testing.T) {
	t.Run("applies every option and returns the same service", func(t *testing.T) {
		service := &myService{}
		options := []func(*myService) error{
			func(s *myService) error {
				s.service = "first"

				return nil
			},
			func(s *myService) error {
				s.service += " second"

				return nil
			},
		}

		result, err := helpers.ApplyOptionsWithError(service, options)

		require.NoError(t, err)
		assert.Same(t, service, result, "The same service should be returned")
		assert.Equal(t, "first second", result.service, "Every option should be applied in order")
	})

	t.Run("handles empty options", func(t *testing.T) {
		service := &myService{}

		result, err := helpers.ApplyOptionsWithError(service, nil)

		require.NoError(t, err)
		assert.Same(t, service, result, "The same service should be returned")
		assert.Empty(t, result.service, "Service value should not be applied")
	})

	t.Run("returns the first error and stops applying options", func(t *testing.T) {
		service := &myService{}
		applied := false
		options := []func(*myService) error{
			func(*myService) error {
				return testconstants.ErrTest1
			},
			func(s *myService) error {
				applied = true
				s.service = "unreachable"

				return nil
			},
		}

		result, err := helpers.ApplyOptionsWithError(service, options)

		require.ErrorIs(t, err, testconstants.ErrTest1)
		assert.Nil(t, result, "No service should be returned on error")
		assert.False(t, applied, "Options after the failing one should not be applied")
		assert.Empty(t, service.service, "Service should not be modified after the error")
	})
}

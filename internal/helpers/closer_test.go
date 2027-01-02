package helpers_test

import (
	"testing"

	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/testing/mocks"
	"github.com/evg4b/uncors/testing/testconstants"
	"github.com/stretchr/testify/assert"
)

func TestMustClose(t *testing.T) {
	t.Run("should correct handle nil pointer", func(t *testing.T) {
		assert.NotPanics(t, func() {
			helpers.MustClose(nil)
		})
	})

	t.Run("correctly close resource without error", func(t *testing.T) {
		assert.NotPanics(t, func() {
			resource := mocks.NewCloserMock(t).CloseMock.Return(nil)

			helpers.MustClose(resource)
		})
	})

	t.Run("panics when resource close returns error", func(t *testing.T) {
		assert.PanicsWithError(t, testconstants.ErrTest1.Error(), func() {
			resource := mocks.NewCloserMock(t).CloseMock.Return(testconstants.ErrTest1)

			helpers.MustClose(resource)
		})
	})
}

package helpers

import "io"

//go:generate go tool minimock -g -i io.Closer -o ../../testing/mocks/closer_mock.go -n CloserMock -p mocks
func MustClose(resource io.Closer) {
	if resource == nil {
		return
	}

	err := resource.Close()
	if err != nil {
		panic(err)
	}
}

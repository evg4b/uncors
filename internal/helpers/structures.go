package helpers

func ApplyOptions[T any, O ~func(*T)](service *T, options []O) *T {
	for _, option := range options {
		option(service)
	}

	return service
}

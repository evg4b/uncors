package helpers

func ApplyOptions[T any](service *T, options []func(*T)) *T {
	for _, option := range options {
		option(service)
	}

	return service
}

func ApplyOptionsWithError[T any](service *T, options []func(*T) error) (*T, error) {
	for _, option := range options {
		err := option(service)
		if err != nil {
			return nil, err
		}
	}

	return service, nil
}

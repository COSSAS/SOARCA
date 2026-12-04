package mock_token_source

import (
	"github.com/stretchr/testify/mock"
)

type Mock_TokenSource struct {
	mock.Mock
}

func (source *Mock_TokenSource) Token(client string) (string, error) {
	args := source.Called(client)
	return args.String(0), args.Error(1)
}

func (source *Mock_TokenSource) Invalidate(client string) {
	source.Called(client)
}

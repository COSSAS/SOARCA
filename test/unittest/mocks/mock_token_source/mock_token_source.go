package mock_token_source

import (
	"github.com/stretchr/testify/mock"
)

type MockTokenSource struct {
	mock.Mock
}

func (source *MockTokenSource) Token(client string) (string, error) {
	args := source.Called(client)
	return args.String(0), args.Error(1)
}

func (source *MockTokenSource) Invalidate(client string) {
	source.Called(client)
}

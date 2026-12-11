package account

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

var repoError = errors.New("some repo error")

func TestService_RegisterUser(t *testing.T) {
	var (
		accRepo *AccountRepoMock
		service *Service
		request *RegisterRequest
	)

	setup := func(t *testing.T, err error) {
		accRepo = &AccountRepoMock{
			RegisterFunc: func(ctx context.Context, name, email, passhash string, role Role) error {
				require.Equal(t, request.Username, name)
				require.Equal(t, request.Email, email)
				require.Equal(t, RoleUser, role)
				require.NoError(t, bcrypt.CompareHashAndPassword([]byte(passhash), []byte(request.Password)))
				return err
			},
		}
		service = NewService(accRepo)
		request = &RegisterRequest{
			Username: "Username",
			Email:    "email@example.com",
			Password: "very-secret-password",
		}
	}

	type testCase struct {
		name    string
		repoErr error
	}

	testCases := []testCase{
		{name: "must_pass"},
		{name: "must_fail_repo_error", repoErr: repoError},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			setup(t, tc.repoErr)
			ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
			defer cancel()
			err := service.RegisterUser(ctx, request)
			require.ErrorIs(t, err, tc.repoErr)
			require.Len(t, accRepo.RegisterCalls(), 1)
		})
	}
}

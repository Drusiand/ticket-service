package account

import (
	"context"

	"golang.org/x/crypto/bcrypt"
)

type Role string

const (
	RoleAdmin      Role = "admin"
	RoleUser       Role = "user"
	RoleController Role = "controller"
)

//go:generate moq -out account_repo_moq_test.go . AccountRepo
type AccountRepo interface {
	Register(ctx context.Context, name, email, passhash string, role Role) error
}

type Service struct {
	repo AccountRepo
}

func NewService(repo AccountRepo) *Service {
	return &Service{
		repo: repo,
	}
}

func (s *Service) RegisterUser(ctx context.Context, req *RegisterRequest) error {
	passHash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.repo.Register(ctx, req.Username, req.Email, string(passHash), RoleUser)
}

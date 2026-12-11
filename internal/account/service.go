package account

type Role string

const (
	RoleAdmin      Role = "admin"
	RoleUser       Role = "user"
	RoleController Role = "controller"
)

type Service struct {
}

func NewService() *Service {
	return &Service{}
}

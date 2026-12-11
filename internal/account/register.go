package account

type RegisterRequest struct {
	Email    string // TODO: validation in handler `json:"email" validate:"required,email"`
	Username string // TODO: validation in handler `json:"username" validate:"required"`
	Password string // TODO: validation in handler `json:"password" validate:"required"`
}

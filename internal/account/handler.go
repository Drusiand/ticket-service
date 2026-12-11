package account

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

type accountService interface {
	RegisterUser(ctx context.Context, req *RegisterRequest) error
}

type Handler struct {
	service accountService
}

func NewHandler(service accountService) *Handler {
	return &Handler{
		service: service,
	}
}

const registerTimeout = 5 * time.Second

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.Background(), registerTimeout)
	defer cancel()

	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}

	var regRequest *RegisterRequest
	if err := json.Unmarshal(bodyBytes, regRequest); err != nil {
		return
	}

	if err := h.service.RegisterUser(ctx, regRequest); err != nil {
		return
	}

	_, err = w.Write([]byte(`{ok}`))
}

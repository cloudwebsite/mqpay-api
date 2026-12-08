package service

import (
	"context"
	"strings"

	"mqpay/api/ent"
	"mqpay/api/ent/admin"
	"mqpay/api/internal/db"
	"mqpay/api/internal/pkg/secrethash"
	"mqpay/api/internal/snowflake"
)

type AdminAuthService struct {
	db *db.Client
}

func NewAdminAuthService(db *db.Client) *AdminAuthService {
	return &AdminAuthService{db: db}
}

func (s *AdminAuthService) Login(ctx context.Context, username, password string) (*ent.Admin, error) {
	username = strings.TrimSpace(username)
	a, err := s.db.Ent().Admin.Query().Where(admin.UsernameEQ(username)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrUnauthorized
		}
		return nil, err
	}
	if a.Status != "active" || !secrethash.CheckPassword(a.PasswordHash, password) {
		return nil, ErrUnauthorized
	}
	return a, nil
}

func (s *AdminAuthService) NeedsSetup(ctx context.Context) (bool, error) {
	n, err := s.db.Ent().Admin.Query().Count(ctx)
	if err != nil {
		return false, err
	}
	return n == 0, nil
}

type SetupAdminInput struct {
	Username string
	Password string
	Name     string
}

func (s *AdminAuthService) Setup(ctx context.Context, in SetupAdminInput) (*ent.Admin, error) {
	needed, err := s.NeedsSetup(ctx)
	if err != nil {
		return nil, err
	}
	if !needed {
		return nil, ErrConflict
	}
	username := strings.TrimSpace(in.Username)
	password := in.Password
	name := strings.TrimSpace(in.Name)
	if username == "" || len(password) < 8 {
		return nil, ErrInvalid
	}
	if name == "" {
		name = "超级管理员"
	}
	hash, err := secrethash.HashPassword(password)
	if err != nil {
		return nil, err
	}
	id, err := snowflake.NextID()
	if err != nil {
		return nil, err
	}
	return s.db.Ent().Admin.Create().
		SetID(id).
		SetUsername(username).
		SetPasswordHash(hash).
		SetName(name).
		SetStatus("active").
		Save(ctx)
}

func (s *AdminAuthService) ChangePassword(ctx context.Context, adminID int64, oldPassword, newPassword string) error {
	if len(newPassword) < 8 {
		return ErrInvalid
	}
	a, err := s.db.Ent().Admin.Get(ctx, adminID)
	if err != nil {
		if ent.IsNotFound(err) {
			return ErrUnauthorized
		}
		return err
	}
	if a.Status != "active" || !secrethash.CheckPassword(a.PasswordHash, oldPassword) {
		return ErrUnauthorized
	}
	hash, err := secrethash.HashPassword(newPassword)
	if err != nil {
		return err
	}
	_, err = s.db.Ent().Admin.UpdateOneID(adminID).SetPasswordHash(hash).Save(ctx)
	return err
}

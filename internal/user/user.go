package user

import (
	"context"
	"errors"
	"strings"

	"account-book-api/internal/auth"
	"account-book-api/internal/store"
	"account-book-api/internal/timex"
	"account-book-api/internal/ulid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type Service struct {
	Store *store.Store
}

func (s *Service) ResolveOrCreate(ctx context.Context, claims map[string]any) (*store.User, error) {
	sub, _ := claims["sub"].(string)
	if strings.TrimSpace(sub) == "" {
		return nil, errors.New("token missing sub")
	}
	email := auth.ExtractEmail(claims)

	user, err := s.getBySub(ctx, sub)
	if err != nil {
		return nil, err
	}
	if user != nil {
		if email != "" && (user.Email == nil || *user.Email != email) {
			return s.updateEmail(ctx, user.ID, &email)
		}
		return user, nil
	}

	if email != "" {
		byEmail, err := s.getByEmail(ctx, email)
		if err != nil {
			return nil, err
		}
		if byEmail != nil {
			return s.bindSub(ctx, byEmail.ID, sub)
		}
	}

	created, err := s.insert(ctx, ulid.New(), sub, email)
	if err == nil {
		return created, nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		existing, getErr := s.getBySub(ctx, sub)
		if getErr != nil {
			return nil, getErr
		}
		if existing != nil {
			return existing, nil
		}
		if email != "" {
			byEmail, getErr := s.getByEmail(ctx, email)
			if getErr != nil {
				return nil, getErr
			}
			if byEmail != nil {
				return s.bindSub(ctx, byEmail.ID, sub)
			}
		}
	}
	return nil, err
}

func (s *Service) ClearEmailBySub(ctx context.Context, sub string) error {
	_, err := s.Store.Pool.Exec(ctx, `UPDATE users SET email = NULL, updated_at = $2 WHERE logto_sub = $1`, sub, timex.Now())
	return err
}

func (s *Service) getBySub(ctx context.Context, sub string) (*store.User, error) {
	return scanUser(s.Store.Pool.QueryRow(ctx, `SELECT id, logto_sub, email, created_at, updated_at FROM users WHERE logto_sub = $1`, sub))
}

func (s *Service) getByEmail(ctx context.Context, email string) (*store.User, error) {
	return scanUser(s.Store.Pool.QueryRow(ctx, `SELECT id, logto_sub, email, created_at, updated_at FROM users WHERE email = $1 LIMIT 1`, email))
}

func (s *Service) insert(ctx context.Context, id, sub, email string) (*store.User, error) {
	now := timex.Now()
	var emailArg any
	if email != "" {
		emailArg = email
	}
	_, err := s.Store.Pool.Exec(ctx, `INSERT INTO users (id, logto_sub, email, created_at, updated_at) VALUES ($1,$2,$3,$4,$5)`, id, sub, emailArg, now, now)
	if err != nil {
		return nil, err
	}
	return s.getBySub(ctx, sub)
}

func (s *Service) updateEmail(ctx context.Context, id string, email *string) (*store.User, error) {
	_, err := s.Store.Pool.Exec(ctx, `UPDATE users SET email = $2, updated_at = $3 WHERE id = $1`, id, email, timex.Now())
	if err != nil {
		return nil, err
	}
	return scanUser(s.Store.Pool.QueryRow(ctx, `SELECT id, logto_sub, email, created_at, updated_at FROM users WHERE id = $1`, id))
}

func (s *Service) bindSub(ctx context.Context, id, sub string) (*store.User, error) {
	_, err := s.Store.Pool.Exec(ctx, `UPDATE users SET logto_sub = $2, updated_at = $3 WHERE id = $1`, id, sub, timex.Now())
	if err != nil {
		return nil, err
	}
	return scanUser(s.Store.Pool.QueryRow(ctx, `SELECT id, logto_sub, email, created_at, updated_at FROM users WHERE id = $1`, id))
}

func scanUser(row pgx.Row) (*store.User, error) {
	var u store.User
	err := row.Scan(&u.ID, &u.LogtoSub, &u.Email, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// User соответствует схеме User из контракта API.
type User struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
}

// Ошибки хранилища, которые API превращает в ответы клиенту.
var (
	ErrNotFound = errors.New("user not found")
	ErrConflict = errors.New("username already exists")
)

const userColumns = "id, username, first_name, last_name, email, phone"

// uniqueViolation - SQLSTATE ошибки нарушения уникальности.
const uniqueViolation = "23505"

// CreateUser добавляет пользователя и возвращает его с назначенным id.
func (s *Store) CreateUser(ctx context.Context, user User) (User, error) {
	query := `INSERT INTO users (username, first_name, last_name, email, phone)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING ` + userColumns

	return scanUser(s.db.QueryRowContext(ctx, query,
		user.Username, user.FirstName, user.LastName, user.Email, user.Phone))
}

// GetUser возвращает пользователя по id.
func (s *Store) GetUser(ctx context.Context, id int64) (User, error) {
	query := `SELECT ` + userColumns + ` FROM users WHERE id = $1`

	return scanUser(s.db.QueryRowContext(ctx, query, id))
}

// UpdateUser заменяет данные пользователя. Если username равен nil,
// текущее имя пользователя сохраняется.
func (s *Store) UpdateUser(ctx context.Context, id int64, username *string, user User) (User, error) {
	query := `UPDATE users
		SET username = COALESCE($2, username), first_name = $3, last_name = $4, email = $5, phone = $6
		WHERE id = $1
		RETURNING ` + userColumns

	var newUsername any // nil превращается в NULL
	if username != nil {
		newUsername = *username
	}
	return scanUser(s.db.QueryRowContext(ctx, query,
		id, newUsername, user.FirstName, user.LastName, user.Email, user.Phone))
}

// DeleteUser удаляет пользователя по id.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = $1`, id)
	if err != nil {
		return classify(err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if deleted == 0 {
		return ErrNotFound
	}
	return nil
}

func scanUser(row *sql.Row) (User, error) {
	var user User
	err := row.Scan(&user.ID, &user.Username, &user.FirstName,
		&user.LastName, &user.Email, &user.Phone)
	if err != nil {
		return User{}, classify(err)
	}
	return user, nil
}

// classify переводит ошибки драйвера в ошибки хранилища.
func classify(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return ErrConflict
	}
	return err
}

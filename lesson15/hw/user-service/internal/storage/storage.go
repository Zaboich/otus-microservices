// Package storage хранит пользователей в PostgreSQL.
package storage

import (
	"context"
	"database/sql"
	"net"
	"net/url"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // драйвер "pgx" для database/sql
)

// Connection - параметры подключения к базе данных.
type Connection struct {
	Host     string
	Port     string
	Name     string
	User     string
	Password string
}

// Store - пул соединений с запросами к таблице users.
type Store struct {
	db *sql.DB
}

// Open создаёт пул соединений и проверяет его запросом: сервис без доступной
// базы данных не стартует.
func Open(ctx context.Context, conn Connection) (*Store, error) {
	dsn := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(conn.User, conn.Password),
		Host:   net.JoinHostPort(conn.Host, conn.Port),
		Path:   conn.Name,
	}
	dsn.RawQuery = url.Values{
		"sslmode":         {"disable"},
		"connect_timeout": {"5"},
	}.Encode()

	db, err := sql.Open("pgx", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// Close закрывает пул соединений.
func (s *Store) Close() error {
	return s.db.Close()
}

// Ready сообщает, отвечает ли база данных и применены ли миграции.
func (s *Store) Ready(ctx context.Context) (bool, error) {
	const query = "SELECT to_regclass('public.users') IS NOT NULL"

	var ready bool
	err := s.db.QueryRowContext(ctx, query).Scan(&ready)
	return ready, err
}

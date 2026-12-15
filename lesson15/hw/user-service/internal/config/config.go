// Package config читает настройки сервиса из переменных окружения.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"

	"user-service/internal/storage"
)

// Config - настройки сервиса.
type Config struct {
	// HTTPPort - порт, на котором сервис принимает запросы.
	HTTPPort int
	// LogLevel - минимальный уровень записей в логе.
	LogLevel slog.Level
	// DB - параметры подключения к базе данных.
	DB storage.Connection
}

// FromEnv читает настройки из переменных окружения. Всё, кроме DB_PASSWORD,
// приходит из ConfigMap, DB_PASSWORD - из Secret.
func FromEnv() (Config, error) {
	cfg := Config{
		HTTPPort: 8000,
		LogLevel: slog.LevelInfo,
		DB:       storage.Connection{Port: "5432"},
	}

	if value := os.Getenv("HTTP_PORT"); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			return Config{}, fmt.Errorf("HTTP_PORT=%q: expected a port number", value)
		}
		cfg.HTTPPort = port
	}

	if value := os.Getenv("LOG_LEVEL"); value != "" {
		var level slog.Level
		if err := level.UnmarshalText([]byte(value)); err != nil {
			return Config{}, fmt.Errorf("LOG_LEVEL=%q: expected debug, info, warn or error", value)
		}
		cfg.LogLevel = level
	}

	if value := os.Getenv("DB_PORT"); value != "" {
		port, err := strconv.ParseUint(value, 10, 16)
		if err != nil || port < 1 {
			return Config{}, fmt.Errorf("DB_PORT=%q: expected a port number", value)
		}
		cfg.DB.Port = value
	}

	for _, field := range []struct {
		env  string
		dest *string
	}{
		{"DB_HOST", &cfg.DB.Host},
		{"DB_NAME", &cfg.DB.Name},
		{"DB_USER", &cfg.DB.User},
		{"DB_PASSWORD", &cfg.DB.Password},
	} {
		*field.dest = os.Getenv(field.env)
		if *field.dest == "" {
			return Config{}, fmt.Errorf("%s is required", field.env)
		}
	}

	return cfg, nil
}

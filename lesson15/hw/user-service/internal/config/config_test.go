package config

import (
	"log/slog"
	"strings"
	"testing"

	"user-service/internal/storage"
)

// setDatabaseEnv задаёт обязательные переменные подключения к базе данных.
func setDatabaseEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DB_HOST", "postgres-postgresql")
	t.Setenv("DB_NAME", "users")
	t.Setenv("DB_USER", "app")
	t.Setenv("DB_PASSWORD", "secret")
}

func TestFromEnvDefaults(t *testing.T) {
	for _, name := range []string{"HTTP_PORT", "LOG_LEVEL", "DB_PORT"} {
		t.Setenv(name, "")
	}
	setDatabaseEnv(t)

	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	want := Config{
		HTTPPort: 8000,
		LogLevel: slog.LevelInfo,
		DB: storage.Connection{
			Host: "postgres-postgresql", Port: "5432", Name: "users", User: "app", Password: "secret",
		},
	}
	if cfg != want {
		t.Errorf("FromEnv() = %+v, want %+v", cfg, want)
	}
}

func TestFromEnvOverrides(t *testing.T) {
	setDatabaseEnv(t)
	t.Setenv("HTTP_PORT", "9000")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("DB_PORT", "5433")

	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.HTTPPort != 9000 || cfg.LogLevel != slog.LevelDebug || cfg.DB.Port != "5433" {
		t.Errorf("FromEnv() = HTTPPort %d, LogLevel %v, DB.Port %q; want 9000, DEBUG, 5433",
			cfg.HTTPPort, cfg.LogLevel, cfg.DB.Port)
	}
}

func TestFromEnvErrors(t *testing.T) {
	tests := []struct {
		name  string
		env   map[string]string
		wants string
	}{
		{"missing DB_HOST", map[string]string{"DB_HOST": ""}, "DB_HOST is required"},
		{"missing DB_PASSWORD", map[string]string{"DB_PASSWORD": ""}, "DB_PASSWORD is required"},
		{"HTTP_PORT is not a number", map[string]string{"HTTP_PORT": "http"}, "HTTP_PORT"},
		{"HTTP_PORT is out of range", map[string]string{"HTTP_PORT": "70000"}, "HTTP_PORT"},
		{"LOG_LEVEL is unknown", map[string]string{"LOG_LEVEL": "verbose"}, "LOG_LEVEL"},
		{"DB_PORT is not a number", map[string]string{"DB_PORT": "five"}, "DB_PORT"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setDatabaseEnv(t)
			for name, value := range test.env {
				t.Setenv(name, value)
			}

			_, err := FromEnv()
			if err == nil || !strings.Contains(err.Error(), test.wants) {
				t.Fatalf("FromEnv() error = %v, want an error mentioning %q", err, test.wants)
			}
		})
	}
}

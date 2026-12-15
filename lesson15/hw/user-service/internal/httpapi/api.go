// Package httpapi реализует HTTP API сервиса пользователей.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"user-service/internal/storage"
)

// BasePath - префикс всех путей API, как в секции servers контракта.
const BasePath = "/api/v1"

// requestTimeout ограничивает один запрос вместе с его запросами к базе данных.
const requestTimeout = 5 * time.Second

// Store - хранилище, с которым работает API.
type Store interface {
	CreateUser(ctx context.Context, user storage.User) (storage.User, error)
	GetUser(ctx context.Context, id int64) (storage.User, error)
	UpdateUser(ctx context.Context, id int64, username *string, user storage.User) (storage.User, error)
	DeleteUser(ctx context.Context, id int64) error
	Ready(ctx context.Context) (bool, error)
}

// API обслуживает API пользователей и проверки здоровья.
type API struct {
	store  Store
	logger *slog.Logger
}

// New возвращает HTTP обработчик сервиса.
func New(store Store, logger *slog.Logger) http.Handler {
	api := &API{store: store, logger: logger}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", api.health)
	mux.HandleFunc("GET /ready", api.ready)

	// Шаблон с методом конкретнее шаблона без метода, поэтому шаблоны без метода
	// получают только запросы с остальными методами и отвечают на них кодом 405.
	mux.HandleFunc("POST "+BasePath+"/user", api.createUser)
	mux.HandleFunc(BasePath+"/user", api.methodNotAllowed("POST"))

	mux.HandleFunc("GET "+BasePath+"/user/{userId}", api.getUser)
	mux.HandleFunc("PUT "+BasePath+"/user/{userId}", api.updateUser)
	mux.HandleFunc("DELETE "+BasePath+"/user/{userId}", api.deleteUser)
	mux.HandleFunc(BasePath+"/user/{userId}", api.methodNotAllowed("GET, PUT, DELETE"))

	// Всё остальное под базовым путем - неизвестный путь API.
	mux.HandleFunc(BasePath+"/", api.notFound)

	return api.logRequests(mux)
}

// health отвечает для liveness пробы: процесс жив, пока отвечает на запросы.
func (a *API) health(w http.ResponseWriter, _ *http.Request) {
	a.writeJSON(w, http.StatusOK, statusBody{Status: "OK"})
}

// ready отвечает для readiness пробы: подавать трафик можно, когда база
// данных доступна и миграции применены.
func (a *API) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := a.withTimeout(r)
	defer cancel()

	ready, err := a.store.Ready(ctx)
	switch {
	case err != nil:
		a.logger.Warn("readiness check failed", "error", err)
		a.writeJSON(w, http.StatusServiceUnavailable, statusBody{Status: "database is not available"})
	case !ready:
		a.writeJSON(w, http.StatusServiceUnavailable, statusBody{Status: "migrations are not applied"})
	default:
		a.writeJSON(w, http.StatusOK, statusBody{Status: "OK"})
	}
}

func (a *API) methodNotAllowed(allow string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", allow)
		a.writeError(w, http.StatusMethodNotAllowed, "method "+r.Method+" is not allowed")
	}
}

func (a *API) notFound(w http.ResponseWriter, _ *http.Request) {
	a.writeError(w, http.StatusNotFound, "resource not found")
}

// statusBody - тело ответа проверок здоровья.
type statusBody struct {
	Status string `json:"status"`
}

// statusRecorder запоминает статус ответа для лога запроса.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (rec *statusRecorder) WriteHeader(status int) {
	rec.status = status
	rec.ResponseWriter.WriteHeader(status)
}

// Unwrap даёт доступ к исходному ResponseWriter, например к http.Flusher.
func (rec *statusRecorder) Unwrap() http.ResponseWriter {
	return rec.ResponseWriter
}

// logRequests пишет в лог одну запись на запрос. Проверки здоровья
// пропускаются, чтобы пробы не зашумляли лог.
func (a *API) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" || r.URL.Path == "/ready" {
			next.ServeHTTP(w, r)
			return
		}

		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		a.logger.Info("request handled",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

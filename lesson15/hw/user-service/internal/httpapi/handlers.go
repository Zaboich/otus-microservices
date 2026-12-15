package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"user-service/internal/storage"
)

// errorBody соответствует схеме Error из контракта.
type errorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (a *API) createUser(w http.ResponseWriter, r *http.Request) {
	in, err := decodeUser(w, r)
	if err != nil {
		a.writeError(w, statusForBodyError(err), err.Error())
		return
	}
	user, err := in.forCreate()
	if err != nil {
		a.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := a.withTimeout(r)
	defer cancel()
	created, err := a.store.CreateUser(ctx, user)
	if err != nil {
		a.writeStoreError(w, r, err)
		return
	}

	w.Header().Set("Location", BasePath+"/user/"+strconv.FormatInt(created.ID, 10))
	a.writeJSON(w, http.StatusCreated, created)
}

func (a *API) getUser(w http.ResponseWriter, r *http.Request) {
	id, ok := a.userID(w, r)
	if !ok {
		return
	}

	ctx, cancel := a.withTimeout(r)
	defer cancel()
	user, err := a.store.GetUser(ctx, id)
	if err != nil {
		a.writeStoreError(w, r, err)
		return
	}
	a.writeJSON(w, http.StatusOK, user)
}

func (a *API) updateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := a.userID(w, r)
	if !ok {
		return
	}
	in, err := decodeUser(w, r)
	if err != nil {
		a.writeError(w, statusForBodyError(err), err.Error())
		return
	}
	username, user, err := in.forUpdate()
	if err != nil {
		a.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := a.withTimeout(r)
	defer cancel()
	updated, err := a.store.UpdateUser(ctx, id, username, user)
	if err != nil {
		a.writeStoreError(w, r, err)
		return
	}
	a.writeJSON(w, http.StatusOK, updated)
}

func (a *API) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := a.userID(w, r)
	if !ok {
		return
	}

	ctx, cancel := a.withTimeout(r)
	defer cancel()
	if err := a.store.DeleteUser(ctx, id); err != nil {
		a.writeStoreError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// userID читает userId из пути. По контракту это целое положительное число.
func (a *API) userID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("userId"), 10, 64)
	if err != nil || id <= 0 {
		a.writeError(w, http.StatusBadRequest, "userId must be a positive integer")
		return 0, false
	}
	return id, true
}

func (a *API) withTimeout(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), requestTimeout)
}

// writeStoreError превращает ошибки хранилища в ответы по схеме Error.
// Причина внутренней ошибки остаётся в логе, клиент получает общий ответ.
func (a *API) writeStoreError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, storage.ErrNotFound):
		a.writeError(w, http.StatusNotFound, "user not found")
	case errors.Is(err, storage.ErrConflict):
		a.writeError(w, http.StatusConflict, "username already exists")
	default:
		a.logger.Error("database request failed",
			"method", r.Method, "path", r.URL.Path, "error", err)
		a.writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func statusForBodyError(err error) int {
	if errors.Is(err, errBodyTooLarge) {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}

func (a *API) writeError(w http.ResponseWriter, status int, message string) {
	a.writeJSON(w, status, errorBody{Code: status, Message: message})
}

func (a *API) writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		// Статус уже отправлен, остаётся только записать сбой в лог.
		a.logger.Error("write response body", "error", err)
	}
}

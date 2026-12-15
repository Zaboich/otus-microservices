package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"user-service/internal/storage"
)

// fakeStore хранит пользователей в памяти и повторяет ошибки настоящего хранилища.
type fakeStore struct {
	mu       sync.Mutex
	users    map[int64]storage.User
	nextID   int64
	ready    bool
	failWith error
}

func newFakeStore() *fakeStore {
	return &fakeStore{users: map[int64]storage.User{}, nextID: 1, ready: true}
}

func (s *fakeStore) CreateUser(_ context.Context, user storage.User) (storage.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.failWith != nil {
		return storage.User{}, s.failWith
	}
	if s.findByUsername(user.Username) != 0 {
		return storage.User{}, storage.ErrConflict
	}
	user.ID = s.nextID
	s.nextID++
	s.users[user.ID] = user
	return user, nil
}

func (s *fakeStore) GetUser(_ context.Context, id int64) (storage.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.failWith != nil {
		return storage.User{}, s.failWith
	}
	user, ok := s.users[id]
	if !ok {
		return storage.User{}, storage.ErrNotFound
	}
	return user, nil
}

func (s *fakeStore) UpdateUser(_ context.Context, id int64, username *string, user storage.User) (storage.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.failWith != nil {
		return storage.User{}, s.failWith
	}
	current, ok := s.users[id]
	if !ok {
		return storage.User{}, storage.ErrNotFound
	}
	user.ID, user.Username = id, current.Username
	if username != nil {
		if other := s.findByUsername(*username); other != 0 && other != id {
			return storage.User{}, storage.ErrConflict
		}
		user.Username = *username
	}
	s.users[id] = user
	return user, nil
}

func (s *fakeStore) DeleteUser(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.failWith != nil {
		return s.failWith
	}
	if _, ok := s.users[id]; !ok {
		return storage.ErrNotFound
	}
	delete(s.users, id)
	return nil
}

func (s *fakeStore) Ready(context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.failWith != nil {
		return false, s.failWith
	}
	return s.ready, nil
}

// findByUsername вызывается только с удержанным s.mu.
func (s *fakeStore) findByUsername(username string) int64 {
	for id, user := range s.users {
		if user.Username == username {
			return id
		}
	}
	return 0
}

// john и julie - пользователи из примеров контракта.
const (
	john  = `{"username":"johndoe589","firstName":"John","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71002003040"}`
	julie = `{"firstName":"Julie","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71004242424"}`
)

var johnUser = storage.User{
	ID: 1, Username: "johndoe589", FirstName: "John", LastName: "Doe",
	Email: "bestjohn@doe.com", Phone: "+71002003040",
}

type response struct {
	status int
	header http.Header
	body   string
}

func newTestServer(t *testing.T) (*httptest.Server, *fakeStore) {
	t.Helper()

	store := newFakeStore()
	server := httptest.NewServer(New(store, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(server.Close)
	return server, store
}

func send(t *testing.T, server *httptest.Server, method, path string) response {
	t.Helper()
	return sendBody(t, server, method, path, "")
}

func sendBody(t *testing.T, server *httptest.Server, method, path, body string) response {
	t.Helper()

	request, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")

	res, err := server.Client().Do(request)
	if err != nil {
		t.Fatalf("send request: %v", err)
	}
	defer res.Body.Close()

	payload, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return response{status: res.StatusCode, header: res.Header, body: string(payload)}
}

func createJohn(t *testing.T, server *httptest.Server) {
	t.Helper()
	if res := sendBody(t, server, http.MethodPost, "/api/v1/user", john); res.status != http.StatusCreated {
		t.Fatalf("create user: status %d, body %s", res.status, res.body)
	}
}

func decodeUserBody(t *testing.T, res response) storage.User {
	t.Helper()

	var user storage.User
	if err := json.Unmarshal([]byte(res.body), &user); err != nil {
		t.Fatalf("response body %q is not a user: %v", res.body, err)
	}
	return user
}

func decodeStatus(t *testing.T, res response) string {
	t.Helper()

	var body statusBody
	if err := json.Unmarshal([]byte(res.body), &body); err != nil {
		t.Fatalf("response body %q is not a status: %v", res.body, err)
	}
	return body.Status
}

// assertError проверяет ответ по схеме Error.
func assertError(t *testing.T, res response, status int, message string) {
	t.Helper()

	var got errorBody
	if err := json.Unmarshal([]byte(res.body), &got); err != nil {
		t.Fatalf("response body %q is not an error: %v", res.body, err)
	}
	if res.status != status || got != (errorBody{Code: status, Message: message}) {
		t.Fatalf("response = %d %s; want %d with code %d and message %q",
			res.status, res.body, status, status, message)
	}
}

func TestCreateUser(t *testing.T) {
	server, _ := newTestServer(t)

	res := sendBody(t, server, http.MethodPost, "/api/v1/user", john)
	if user := decodeUserBody(t, res); res.status != http.StatusCreated || user != johnUser {
		t.Fatalf("response = %d %+v; want 201 %+v", res.status, user, johnUser)
	}
	if want := "/api/v1/user/1"; res.header.Get("Location") != want {
		t.Errorf("Location = %q, want %q", res.header.Get("Location"), want)
	}
	if want := "application/json; charset=utf-8"; res.header.Get("Content-Type") != want {
		t.Errorf("Content-Type = %q, want %q", res.header.Get("Content-Type"), want)
	}

	// Имена полей в JSON совпадают со схемой User контракта.
	var fields map[string]any
	if err := json.Unmarshal([]byte(res.body), &fields); err != nil {
		t.Fatalf("response body %q is not JSON: %v", res.body, err)
	}
	want := map[string]bool{"id": true, "username": true, "firstName": true, "lastName": true, "email": true, "phone": true}
	for name := range fields {
		if !want[name] {
			t.Errorf("response has unexpected field %q", name)
		}
		delete(want, name)
	}
	for name := range want {
		t.Errorf("response is missing field %q", name)
	}
}

func TestCreateUserRejectsInvalidBody(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		message string
	}{
		{"empty body", "", "request body must be a JSON object"},
		{"malformed JSON", `{"username":`, "request body must be a JSON object"},
		{"two objects", john + john, "request body must contain a single JSON object"},
		{"unknown field", `{"username":"johndoe","first_name":"John"}`, `unknown field "first_name"`},
		{"field of wrong type", `{"username":42}`, "request body must be a JSON object"},
		{"missing username", `{"firstName":"John"}`, `field "username" is required`},
		{"blank username", `{"username":"   "}`, `field "username" must not be empty`},
		{"too long username", `{"username":"` + strings.Repeat("a", 257) + `"}`, `field "username" must be at most 256 characters`},
		{"invalid email", `{"username":"johndoe","email":"john"}`, `field "email" must be an email address`},
		{"email with display name", `{"username":"johndoe","email":"John <john@doe.com>"}`, `field "email" must be an email address`},
		{"invalid phone", `{"username":"johndoe","phone":"call me"}`, `field "phone" must be a phone number`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server, _ := newTestServer(t)

			res := sendBody(t, server, http.MethodPost, "/api/v1/user", test.body)
			assertError(t, res, http.StatusBadRequest, test.message)
		})
	}
}

func TestCreateUserRejectsLargeBody(t *testing.T) {
	server, _ := newTestServer(t)

	body := `{"username":"` + strings.Repeat("a", maxBodyBytes) + `"}`
	res := sendBody(t, server, http.MethodPost, "/api/v1/user", body)
	assertError(t, res, http.StatusRequestEntityTooLarge, "request body is too large")
}

func TestCreateUserWithOptionalFieldsOnly(t *testing.T) {
	server, _ := newTestServer(t)

	res := sendBody(t, server, http.MethodPost, "/api/v1/user", `{"username":"johndoe"}`)
	want := storage.User{ID: 1, Username: "johndoe"}
	if user := decodeUserBody(t, res); res.status != http.StatusCreated || user != want {
		t.Fatalf("response = %d %+v; want 201 %+v", res.status, user, want)
	}
}

func TestCreateUserConflict(t *testing.T) {
	server, _ := newTestServer(t)
	createJohn(t, server)

	res := sendBody(t, server, http.MethodPost, "/api/v1/user", john)
	assertError(t, res, http.StatusConflict, "username already exists")
}

func TestGetUser(t *testing.T) {
	server, _ := newTestServer(t)
	createJohn(t, server)

	if res := send(t, server, http.MethodGet, "/api/v1/user/1"); res.status != http.StatusOK || decodeUserBody(t, res) != johnUser {
		t.Fatalf("response = %d %s; want 200 %s", res.status, res.body, john)
	}

	res := send(t, server, http.MethodGet, "/api/v1/user/42")
	assertError(t, res, http.StatusNotFound, "user not found")

	for _, path := range []string{"/api/v1/user/abc", "/api/v1/user/0", "/api/v1/user/-1", "/api/v1/user/1.5"} {
		res := send(t, server, http.MethodGet, path)
		assertError(t, res, http.StatusBadRequest, "userId must be a positive integer")
	}
}

func TestUpdateUser(t *testing.T) {
	t.Run("changes profile and keeps an absent username", func(t *testing.T) {
		server, _ := newTestServer(t)
		createJohn(t, server)

		res := sendBody(t, server, http.MethodPut, "/api/v1/user/1", julie)
		want := storage.User{
			ID: 1, Username: "johndoe589", FirstName: "Julie", LastName: "Doe",
			Email: "bestjohn@doe.com", Phone: "+71004242424",
		}
		if user := decodeUserBody(t, res); res.status != http.StatusOK || user != want {
			t.Fatalf("response = %d %+v; want 200 %+v", res.status, user, want)
		}
		if got := send(t, server, http.MethodGet, "/api/v1/user/1"); decodeUserBody(t, got) != want {
			t.Errorf("stored user = %s; want %+v", got.body, want)
		}
	})

	t.Run("changes a passed username", func(t *testing.T) {
		server, _ := newTestServer(t)
		createJohn(t, server)

		res := sendBody(t, server, http.MethodPut, "/api/v1/user/1", `{"username":"juliedoe","firstName":"Julie"}`)
		want := storage.User{ID: 1, Username: "juliedoe", FirstName: "Julie"}
		if user := decodeUserBody(t, res); res.status != http.StatusOK || user != want {
			t.Fatalf("response = %d %+v; want 200 %+v", res.status, user, want)
		}
	})

	t.Run("rejects the username of another user", func(t *testing.T) {
		server, _ := newTestServer(t)
		createJohn(t, server)
		sendBody(t, server, http.MethodPost, "/api/v1/user", `{"username":"janedoe"}`)

		res := sendBody(t, server, http.MethodPut, "/api/v1/user/2", `{"username":"johndoe589"}`)
		assertError(t, res, http.StatusConflict, "username already exists")
	})

	t.Run("unknown user", func(t *testing.T) {
		server, _ := newTestServer(t)

		res := sendBody(t, server, http.MethodPut, "/api/v1/user/42", julie)
		assertError(t, res, http.StatusNotFound, "user not found")
	})

	t.Run("invalid body", func(t *testing.T) {
		server, _ := newTestServer(t)
		createJohn(t, server)

		res := sendBody(t, server, http.MethodPut, "/api/v1/user/1", `{"email":"john"}`)
		assertError(t, res, http.StatusBadRequest, `field "email" must be an email address`)
	})
}

func TestDeleteUser(t *testing.T) {
	server, _ := newTestServer(t)
	createJohn(t, server)

	if res := send(t, server, http.MethodDelete, "/api/v1/user/1"); res.status != http.StatusNoContent || res.body != "" {
		t.Fatalf("response = %d %q; want 204 without body", res.status, res.body)
	}

	res := send(t, server, http.MethodGet, "/api/v1/user/1")
	assertError(t, res, http.StatusNotFound, "user not found")

	res = send(t, server, http.MethodDelete, "/api/v1/user/1")
	assertError(t, res, http.StatusNotFound, "user not found")
}

func TestMethodNotAllowed(t *testing.T) {
	tests := []struct {
		method string
		path   string
		allow  string
	}{
		{http.MethodGet, "/api/v1/user", "POST"},
		{http.MethodPut, "/api/v1/user", "POST"},
		{http.MethodPatch, "/api/v1/user/1", "GET, PUT, DELETE"},
		{http.MethodPost, "/api/v1/user/1", "GET, PUT, DELETE"},
	}
	for _, test := range tests {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			server, _ := newTestServer(t)

			res := send(t, server, test.method, test.path)
			assertError(t, res, http.StatusMethodNotAllowed, "method "+test.method+" is not allowed")
			if res.header.Get("Allow") != test.allow {
				t.Errorf("Allow = %q, want %q", res.header.Get("Allow"), test.allow)
			}
		})
	}
}

func TestUnknownPath(t *testing.T) {
	for _, path := range []string{"/api/v1/users", "/api/v1/user/1/extra", "/api/v1"} {
		t.Run(path, func(t *testing.T) {
			server, _ := newTestServer(t)

			res := send(t, server, http.MethodGet, path)
			assertError(t, res, http.StatusNotFound, "resource not found")
		})
	}
}

func TestHealth(t *testing.T) {
	server, _ := newTestServer(t)

	res := send(t, server, http.MethodGet, "/health")
	if res.status != http.StatusOK || decodeStatus(t, res) != "OK" {
		t.Fatalf("response = %d %s; want 200 with status OK", res.status, res.body)
	}
}

func TestReady(t *testing.T) {
	server, store := newTestServer(t)

	if res := send(t, server, http.MethodGet, "/ready"); res.status != http.StatusOK || decodeStatus(t, res) != "OK" {
		t.Fatalf("response = %d %s; want 200 with status OK", res.status, res.body)
	}

	store.mu.Lock()
	store.ready = false
	store.mu.Unlock()
	res := send(t, server, http.MethodGet, "/ready")
	if res.status != http.StatusServiceUnavailable || decodeStatus(t, res) != "migrations are not applied" {
		t.Fatalf("response = %d %s; want 503 with status migrations are not applied", res.status, res.body)
	}

	store.mu.Lock()
	store.failWith = errors.New("connection refused")
	store.mu.Unlock()
	res = send(t, server, http.MethodGet, "/ready")
	if res.status != http.StatusServiceUnavailable || decodeStatus(t, res) != "database is not available" {
		t.Fatalf("response = %d %s; want 503 with status database is not available", res.status, res.body)
	}
}

func TestStoreFailureIsNotLeaked(t *testing.T) {
	server, store := newTestServer(t)
	createJohn(t, server)

	store.mu.Lock()
	store.failWith = errors.New("the database system is shutting down")
	store.mu.Unlock()

	for _, test := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/user/1"},
		{http.MethodPut, "/api/v1/user/1"},
		{http.MethodDelete, "/api/v1/user/1"},
	} {
		res := sendBody(t, server, test.method, test.path, julie)
		assertError(t, res, http.StatusInternalServerError, "internal error")
		if strings.Contains(res.body, "shutting down") {
			t.Errorf("response %q leaks the database error", res.body)
		}
	}
}

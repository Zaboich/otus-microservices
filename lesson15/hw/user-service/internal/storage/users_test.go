package storage

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// TestStore проверяет хранилище на настоящем PostgreSQL. Адрес базы берётся
// из TEST_DATABASE_URL, без него тест пропускается.
func TestStore(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}

	// База для тестов одноразовая: каждый запуск начинается с пустой схемы.
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS schema_migrations, users CASCADE`); err != nil {
		t.Fatalf("clean the schema: %v", err)
	}

	store, err := Open(ctx, connectionFromURL(t, dsn))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()

	t.Run("ready requires migrations", func(t *testing.T) {
		ready, err := store.Ready(ctx)
		if err != nil || ready {
			t.Fatalf("Ready() = %v, %v; want false, <nil>", ready, err)
		}
	})

	applyMigrations(t, db)

	t.Run("ready after migrations", func(t *testing.T) {
		ready, err := store.Ready(ctx)
		if err != nil || !ready {
			t.Fatalf("Ready() = %v, %v; want true, <nil>", ready, err)
		}
	})

	t.Run("create and get", func(t *testing.T) {
		truncate(t, db)

		created, err := store.CreateUser(ctx, john())
		if err != nil {
			t.Fatalf("CreateUser() error = %v", err)
		}
		want := john()
		want.ID = 1
		if created != want {
			t.Errorf("CreateUser() = %+v, want %+v", created, want)
		}
		if got, err := store.GetUser(ctx, created.ID); err != nil || got != want {
			t.Errorf("GetUser() = %+v, %v; want %+v, <nil>", got, err, want)
		}
	})

	t.Run("get missing user", func(t *testing.T) {
		truncate(t, db)

		if _, err := store.GetUser(ctx, 42); !errors.Is(err, ErrNotFound) {
			t.Errorf("GetUser() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("update keeps username when it is nil", func(t *testing.T) {
		truncate(t, db)
		created := createJohn(t, store)

		updated, err := store.UpdateUser(ctx, created.ID, nil, julie())
		if err != nil {
			t.Fatalf("UpdateUser() error = %v", err)
		}
		want := julie()
		want.ID, want.Username = created.ID, john().Username
		if updated != want {
			t.Errorf("UpdateUser() = %+v, want %+v", updated, want)
		}
	})

	t.Run("update changes username when it is set", func(t *testing.T) {
		truncate(t, db)
		created := createJohn(t, store)

		updated, err := store.UpdateUser(ctx, created.ID, ptr("juliedoe"), julie())
		if err != nil {
			t.Fatalf("UpdateUser() error = %v", err)
		}
		want := julie()
		want.ID, want.Username = created.ID, "juliedoe"
		if updated != want {
			t.Errorf("UpdateUser() = %+v, want %+v", updated, want)
		}
	})

	t.Run("update missing user", func(t *testing.T) {
		truncate(t, db)

		if _, err := store.UpdateUser(ctx, 42, nil, julie()); !errors.Is(err, ErrNotFound) {
			t.Errorf("UpdateUser() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("username is unique", func(t *testing.T) {
		truncate(t, db)
		createJohn(t, store)

		if _, err := store.CreateUser(ctx, john()); !errors.Is(err, ErrConflict) {
			t.Errorf("CreateUser() error = %v, want ErrConflict", err)
		}
		other := create(t, store, exampleUser("janedoe", "Jane"))
		if _, err := store.UpdateUser(ctx, other.ID, ptr(john().Username), julie()); !errors.Is(err, ErrConflict) {
			t.Errorf("UpdateUser() error = %v, want ErrConflict", err)
		}
	})

	t.Run("delete", func(t *testing.T) {
		truncate(t, db)
		created := createJohn(t, store)

		if err := store.DeleteUser(ctx, created.ID); err != nil {
			t.Fatalf("DeleteUser() error = %v", err)
		}
		if _, err := store.GetUser(ctx, created.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("GetUser() after delete error = %v, want ErrNotFound", err)
		}
		if err := store.DeleteUser(ctx, created.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("DeleteUser() of a deleted user error = %v, want ErrNotFound", err)
		}
	})
}

func john() User {
	return exampleUser("johndoe589", "John")
}

func julie() User {
	return User{FirstName: "Julie", LastName: "Doe", Email: "bestjulie@doe.com", Phone: "+71004242424"}
}

// exampleUser возвращает пользователя по образцу примера из контракта.
func exampleUser(username, firstName string) User {
	return User{
		Username:  username,
		FirstName: firstName,
		LastName:  "Doe",
		Email:     "best" + firstName + "@doe.com",
		Phone:     "+71002003040",
	}
}

func create(t *testing.T, store *Store, user User) User {
	t.Helper()
	created, err := store.CreateUser(context.Background(), user)
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	return created
}

func createJohn(t *testing.T, store *Store) User {
	t.Helper()
	return create(t, store, john())
}

func truncate(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), `TRUNCATE users RESTART IDENTITY`); err != nil {
		t.Fatalf("truncate users: %v", err)
	}
}

func ptr(value string) *string {
	return &value
}

func connectionFromURL(t *testing.T, dsn string) Connection {
	t.Helper()

	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	password, _ := parsed.User.Password()
	return Connection{
		Host:     parsed.Hostname(),
		Port:     parsed.Port(),
		Name:     strings.TrimPrefix(parsed.Path, "/"),
		User:     parsed.User.Username(),
		Password: password,
	}
}

// applyMigrations применяет файлы *.up.sql по порядку версий так же, как CLI
// migrate: каждая миграция в транзакции и с записью версии в schema_migrations.
func applyMigrations(t *testing.T, db *sql.DB) {
	t.Helper()

	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version BIGINT NOT NULL PRIMARY KEY,
		dirty   BOOLEAN NOT NULL
	)`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}

	files, err := filepath.Glob(filepath.Join("..", "..", "migrations", "*.up.sql"))
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no migration files found")
	}
	sort.Strings(files)

	for _, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		version, err := strconv.Atoi(strings.SplitN(filepath.Base(file), "_", 2)[0])
		if err != nil {
			t.Fatalf("version of %s: %v", file, err)
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatalf("begin transaction for %s: %v", file, err)
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			t.Fatalf("apply %s: %v", file, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, dirty) VALUES ($1, false)`, version); err != nil {
			tx.Rollback()
			t.Fatalf("record version of %s: %v", file, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatalf("commit %s: %v", file, err)
		}
	}
}

package database_test

import (
	"context"
	"errors"
	"os"
	"strconv"
	"testing"

	"github.com/OpenSlides/openslides-go/datastore/pgtest"
	"github.com/OpenSlides/openslides-media-service/pkg/database"
)

func TestMain(m *testing.M) {
	os.Exit(pgtest.RunTests(m))
}

func TestDatabase(t *testing.T) {
	ctx := context.Background()

	pg, err := pgtest.NewPostgresTest(t)
	if err != nil {
		t.Fatal(err)
	}

	db, err := database.New(
		ctx,
		"localhost",
		port(t, pg),
		name(t, pg),
		user(t, pg),
		"openslides",
	)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// A not existing mediafile returns ErrNotFound.
	if _, err := db.Get(ctx, 1); !errors.Is(err, database.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}

	// Set and get a mediafile.
	if err := db.Set(ctx, 1, "text/plain", []byte("hello")); err != nil {
		t.Fatal(err)
	}

	mediafile, err := db.Get(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if string(mediafile.Data) != "hello" {
		t.Errorf("expected data 'hello', got %q", mediafile.Data)
	}
	if mediafile.Mimetype != "text/plain" {
		t.Errorf("expected mimetype 'text/plain', got %q", mediafile.Mimetype)
	}

	// Set the same id again returns an error.
	if err := db.Set(ctx, 1, "text/plain", []byte("hello")); err == nil {
		t.Error("expected an error on duplicate id")
	}

	// Delete removes the mediafile.
	if err := db.Delete(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Get(ctx, 1); !errors.Is(err, database.ErrNotFound) {
		t.Errorf("expected ErrNotFound after delete, got %v", err)
	}

	// Deleting a mediafile that does not exist is not an error.
	if err := db.Delete(ctx, 99); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func port(t *testing.T, pg *pgtest.PostgresTest) int {
	t.Helper()
	return envInt(t, pg, "DATABASE_PORT")
}

func name(t *testing.T, pg *pgtest.PostgresTest) string {
	t.Helper()
	return pg.Env["DATABASE_NAME"]
}

func user(t *testing.T, pg *pgtest.PostgresTest) string {
	t.Helper()
	return pg.Env["DATABASE_USER"]
}

func envInt(t *testing.T, pg *pgtest.PostgresTest, key string) int {
	t.Helper()
	value, err := strconv.Atoi(pg.Env[key])
	if err != nil {
		t.Fatalf("parse %s: %v", key, err)
	}
	return value
}

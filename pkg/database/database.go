// Package database stores and retrieves mediafile data.
package database

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog/log"
)

//go:embed schema.sql
var schemaFS embed.FS

// ErrNotFound is returned, if the mediafile does not exist.
var ErrNotFound = errors.New("not found")

// Mediafile is a mediafile with its data.
type Mediafile struct {
	Data     []byte
	Mimetype string
}

// Store is the interface to store, retrieve and delete mediafiles. It is
// implemented by Database.
type Store interface {
	Get(ctx context.Context, id int) (Mediafile, error)
	Set(ctx context.Context, id int, mimetype string, data []byte) error
	Delete(ctx context.Context, id int) error
}

// Database stores mediafile data in a postgres database.
type Database struct {
	pool *pgxpool.Pool
}

// New creates a database instance. The schema is created on startup if it does
// not exist yet.
func New(ctx context.Context, host string, port int, database, user string, password string) (*Database, error) {
	url := fmt.Sprintf("postgres://%s:%s@%s:%d/%s", user, password, host, port, database)
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	db := &Database{pool: pool}

	for {
		if err := db.createSchema(ctx); err == nil {
			break
		} else if err := pool.Ping(ctx); err != nil {
			log.Error().Err(err).Msg("Can't connect to database")
			time.Sleep(1 * time.Second)
		} else {
			return nil, fmt.Errorf("create schema: %w", err)
		}
	}

	return db, nil
}

func (db *Database) createSchema(ctx context.Context) error {
	schema, err := schemaFS.ReadFile("schema.sql")
	if err != nil {
		return fmt.Errorf("read schema: %w", err)
	}
	_, err = db.pool.Exec(ctx, string(schema))
	if err != nil {
		return fmt.Errorf("exec schema: %w", err)
	}
	return nil
}

// Close closes the database connection.
func (db *Database) Close() {
	db.pool.Close()
}

// Get returns the mediafile with the given id. If the mediafile does not
// exist, ErrNotFound is returned.
func (db *Database) Get(ctx context.Context, id int) (Mediafile, error) {
	var mediafile Mediafile
	err := db.pool.QueryRow(ctx, `SELECT data, mimetype FROM media.mediafile_data WHERE id = $1`, id).Scan(&mediafile.Data, &mediafile.Mimetype)
	if errors.Is(err, pgx.ErrNoRows) {
		return Mediafile{}, ErrNotFound
	}
	if err != nil {
		return Mediafile{}, fmt.Errorf("query mediafile: %w", err)
	}
	return mediafile, nil
}

// Set adds a new mediafile. If a mediafile with the same id exists already,
// an error is returned.
func (db *Database) Set(ctx context.Context, id int, mimetype string, data []byte) error {
	_, err := db.pool.Exec(ctx, `INSERT INTO media.mediafile_data (id, mimetype, data) VALUES ($1, $2, $3)`, id, mimetype, data)
	if err != nil {
		return fmt.Errorf("insert mediafile: %w", err)
	}
	return nil
}

// Delete removes the mediafile with the given id. Deleting a mediafile that
// does not exist is not an error.
func (db *Database) Delete(ctx context.Context, id int) error {
	if _, err := db.pool.Exec(ctx, `DELETE FROM media.mediafile_data WHERE id = $1`, id); err != nil {
		return fmt.Errorf("delete mediafile: %w", err)
	}
	return nil
}

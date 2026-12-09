// Package database stores and retrieves mediafile data.
package database

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog/log"
)

//go:embed schema.sql
var schemaFS embed.FS

// schemaRetryInterval is the pause between two schema creation retries, if
// the database is not reachable.
const schemaRetryInterval = time.Second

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
	// The URL is built with url.UserPassword, so special characters in the
	// user or password are escaped correctly.
	connectionURL := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(user, password),
		Host:   net.JoinHostPort(host, strconv.Itoa(port)),
		Path:   database,
	}
	config, err := pgxpool.ParseConfig(connectionURL.String())
	if err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	schema, err := schemaFS.ReadFile("schema.sql")
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("read schema: %w", err)
	}

	db := &Database{pool: pool}

	// The schema is created on startup. If the database is not reachable
	// yet, the startup is retried until the context is canceled.
	for {
		_, execErr := db.pool.Exec(ctx, string(schema))
		if execErr == nil {
			return db, nil
		}

		if pingErr := db.pool.Ping(ctx); pingErr != nil {
			log.Error().Err(pingErr).Msg("Can't connect to database")
			select {
			case <-ctx.Done():
				pool.Close()
				return nil, fmt.Errorf("create schema: %w", ctx.Err())
			case <-time.After(schemaRetryInterval):
			}
			continue
		}

		pool.Close()
		return nil, fmt.Errorf("create schema: %w", execErr)
	}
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

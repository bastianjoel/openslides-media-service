package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/OpenSlides/openslides-go/environment"
	"github.com/OpenSlides/openslides-go/oslog"
	"github.com/OpenSlides/openslides-go/redis"
	"github.com/OpenSlides/openslides-media-service/pkg/auth"
	"github.com/OpenSlides/openslides-media-service/pkg/database"
	mediaHttp "github.com/OpenSlides/openslides-media-service/pkg/http"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

var (
	envBind = environment.NewVariable("BIND", ":9006", "Address the server listens on.")

	envDatabaseHost         = environment.NewVariable("MEDIA_DATABASE_HOST", "postgres", "Host of the database server.")
	envDatabasePort         = environment.NewVariable("MEDIA_DATABASE_PORT", "5432", "Port of the database server.")
	envDatabaseName         = environment.NewVariable("MEDIA_DATABASE_NAME", "openslides", "Name of the database.")
	envDatabaseUser         = environment.NewVariable("MEDIA_DATABASE_USER", "openslides", "User for the database.")
	envDatabasePasswordFile = environment.NewVariable("MEDIA_DATABASE_PASSWORD_FILE", "/run/secrets/postgres_password", "File containing the password for the database user.")

	envClientCacheDuration = environment.NewVariable("MEDIA_CLIENT_CACHE_DURATION", "86400", "Max age of the Cache-Control header in seconds. A value of 0 disables the header.")

	envAutoUpdateHost = environment.NewVariable("AUTOUPDATE_HOST", "autoupdate", "Host of the autoupdate service.")
	envAutoUpdatePort = environment.NewVariable("AUTOUPDATE_PORT", "9012", "Port of the autoupdate service.")
)

func main() {
	lookup := new(environment.ForProduction)
	oslog.InitLog(lookup)

	if isDevMode(lookup) {
		log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})
	}

	if err := run(lookup); err != nil {
		log.Fatal().Err(err).Msg("Error during startup")
	}

	log.Info().Msg("Stopped")
}

func run(lookup environment.Environmenter) error {
	ctx, cancel := environment.InterruptContext()
	defer cancel()

	db, err := openDatabase(ctx, lookup)
	if err != nil {
		return fmt.Errorf("connecting to database: %w", err)
	}
	defer db.Close()

	messageBus := redis.New(lookup)
	authService, err := auth.New(lookup, messageBus)
	if err != nil {
		return fmt.Errorf("initializing auth: %w", err)
	}

	authService.Start(ctx, func(err error) {
		log.Err(err).Msg("auth background error")
	})

	serverMux := http.NewServeMux()
	autoUpdatePort, err := parseInt(lookup, envAutoUpdatePort)
	if err != nil {
		return err
	}

	clientCacheDuration, err := parseInt(lookup, envClientCacheDuration)
	if err != nil {
		return err
	}

	mediaHttp.New(mediaHttp.Config{
		AutoUpdateHost:      envAutoUpdateHost.Value(lookup),
		AutoUpdatePort:      autoUpdatePort,
		ClientCacheDuration: clientCacheDuration,
		DevMode:             isDevMode(lookup),
	}, serverMux, db, authService)

	bind := envBind.Value(lookup)
	log.Info().Msgf("Starting server on %s", bind)

	srv := &http.Server{
		Addr:              bind,
		Handler:           serverMux,
		ReadHeaderTimeout: 30 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("listening and serving: %w", err)
		}
	case <-ctx.Done():
		log.Info().Msg("Shutting down server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutting down server: %w", err)
		}
	}

	return nil
}

func openDatabase(ctx context.Context, lookup environment.Environmenter) (*database.CachingDatabase, error) {
	password, err := environment.ReadSecret(lookup, envDatabasePasswordFile)
	if err != nil {
		return nil, fmt.Errorf("reading database password: %w", err)
	}

	port, err := parseInt(lookup, envDatabasePort)
	if err != nil {
		return nil, err
	}

	db, err := database.New(
		ctx,
		envDatabaseHost.Value(lookup),
		port,
		envDatabaseName.Value(lookup),
		envDatabaseUser.Value(lookup),
		password,
	)
	if err != nil {
		return nil, err
	}

	// The Python service used a LRU cache with a capacity of 20.
	return database.NewCachingDatabase(db, 20), nil
}

func parseInt(lookup environment.Environmenter, v environment.Variable) (int, error) {
	value, err := strconv.Atoi(strings.TrimSpace(v.Value(lookup)))
	if err != nil {
		return 0, fmt.Errorf("parsing %s: %w", v.Key, err)
	}
	return value, nil
}

func isDevMode(lookup environment.Environmenter) bool {
	value := strings.ToLower(environment.EnvDevelopment.Value(lookup))
	switch value {
	case "1", "on", "true":
		return true
	default:
		return false
	}
}

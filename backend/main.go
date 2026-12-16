package main

import (
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed demo.json
var demoJSON []byte

func databaseConfig(raw string) (*pgxpool.Config, error) {
	dsn, err := url.Parse(raw)
	if err != nil || (dsn.Scheme != "postgresql" && dsn.Scheme != "postgres") {
		return nil, errors.New("DATABASE_URL must be a PostgreSQL URL")
	}
	params := dsn.Query()
	// Prisma's compatibility option is not a PostgreSQL connection parameter.
	params.Del("pgbouncer")
	dsn.RawQuery = params.Encode()
	config, err := pgxpool.ParseConfig(dsn.String())
	if err != nil {
		return nil, errors.New("invalid DATABASE_URL")
	}
	config.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	config.MaxConns = 5
	return config, nil
}

func run(ctx context.Context) error {
	token := os.Getenv("ARGUS_GO_TOKEN")
	if len(token) < 32 {
		return errors.New("ARGUS_GO_TOKEN must be at least 32 characters")
	}

	s := &store{}
	if os.Getenv("DEMO_MODE") == "false" {
		config, err := databaseConfig(os.Getenv("DATABASE_URL"))
		if err != nil {
			return err
		}
		s.db, err = pgxpool.NewWithConfig(ctx, config)
		if err != nil {
			return errors.New("could not initialize the database pool")
		}
		defer s.db.Close()
	} else if err := json.Unmarshal(demoJSON, &s.demo); err != nil {
		return fmt.Errorf("load demo data: %w", err)
	}

	addr := os.Getenv("ARGUS_GO_ADDR")
	if addr == "" {
		if port := os.Getenv("PORT"); port != "" {
			addr = ":" + port
		} else {
			addr = "127.0.0.1:8080"
		}
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler:           api(s, token),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	defer server.Close()
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	fmt.Println(listener.Addr())
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(timeout)
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func api(s *store, token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	post(mux, "listCves", s.listCves)
	post(mux, "getCve", s.getCve)
	post(mux, "updateCve", s.updateCve)
	post(mux, "updateStatus", s.updateStatus)
	post(mux, "batchUpdateStatus", s.batchUpdateStatus)
	post(mux, "deleteCve", s.deleteCve)
	post(mux, "listComponents", s.listComponents)
	post(mux, "createComponent", s.createComponent)
	post(mux, "updateComponent", s.updateComponent)
	post(mux, "deleteComponent", s.deleteComponent)
	post(mux, "updateCandidate", s.updateCandidate)
	post(mux, "overview", s.overview)
	post(mux, "listAuditEvents", s.listAuditEvents)
	post(mux, "createImportJob", s.createImportJob)
	post(mux, "getImportJob", s.getImportJob)
	post(mux, "prepareImportJob", s.prepareImportJob)
	post(mux, "mergeImportJob", s.mergeImportJob)
	post(mux, "retryImportJob", s.retryImportJob)

	expected := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), expected) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func post[Input, Output any](
	mux *http.ServeMux,
	operation string,
	handler func(context.Context, Input) (Output, error),
) {
	mux.HandleFunc("POST /"+operation, func(w http.ResponseWriter, r *http.Request) {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
		dec.DisallowUnknownFields()
		var input *Input
		if err := dec.Decode(&input); err != nil || input == nil || dec.Decode(new(any)) != io.EOF {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
			return
		}
		result, err := handler(r.Context(), *input)
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, result)
		case errors.Is(err, errConflict):
			writeJSON(w, http.StatusConflict, map[string]string{"error": "conflict"})
		case errors.Is(err, errInvalidMutation):
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		default:
			log.Printf("%s: %v", operation, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "operation_failed"})
		}
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write response: %v", err)
	}
}

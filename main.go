package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/go-playground/validator/v10"
	_ "github.com/joho/godotenv/autoload"
)

// maxBodyBytes caps the size of an accepted request body to guard against
// oversized or malicious payloads.
const maxBodyBytes = 1 << 20 // 1 MiB

// validate is reused across requests; the validator is safe for concurrent use.
var validate = validator.New()

type WebhookTodoPostPayload struct {
	Priority     string            `json:"priority"     validate:"omitempty,len=1,uppercase"`
	CreationDate string            `json:"creationDate" validate:"omitempty,datetime=2006-01-02"`
	Description  string            `json:"description"  validate:"required"`
	Contexts     []string          `json:"contexts"     validate:"dive,required"`
	Projects     []string          `json:"projects"     validate:"dive,required"`
	KVs          map[string]string `json:"kvs"          validate:"dive,required"`
}

// Config holds the runtime configuration, sourced from environment variables.
type Config struct {
	port      string
	authToken string
	todoPath  string
	todoFile  string
}

// loadConfig reads configuration from the environment, applying defaults and
// failing fast when a required value is missing.
func loadConfig() (Config, error) {
	authToken, ok := os.LookupEnv("AUTH_TOKEN")
	if !ok || authToken == "" {
		return Config{}, errors.New("AUTH_TOKEN must be set")
	}

	todoPath := os.Getenv("TODO_PATH")
	if todoPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Config{}, fmt.Errorf("resolve home dir: %w", err)
		}
		todoPath = filepath.Join(home, "git", "todo")
	}
	todoFile := filepath.Join(todoPath, "inbox.txt")

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	return Config{port: port, authToken: authToken, todoPath: todoPath, todoFile: todoFile}, nil
}

func main() {
	cfg, err := loadConfig()
	if err != nil {
		slog.Error("configuration error", "err", err)
		os.Exit(1)
	}

	slog.Info("configuration loaded", "port", cfg.port, "todo_file", cfg.todoFile)

	mux := http.NewServeMux()
	mux.HandleFunc("/webhook/todo", authorize(cfg.authToken, todoHandler(cfg)))

	srv := &http.Server{
		Addr:              ":" + cfg.port,
		Handler:           loggingMiddleware(mux),
		ReadTimeout:       10 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Trigger graceful shutdown on SIGINT/SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("server listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	slog.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("graceful shutdown failed", "err", err)
	}
}

// statusRecorder wraps http.ResponseWriter to capture the status code written,
// so the logging middleware can report it.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// contextKey is an unexported type for context keys to avoid collisions.
type contextKey string

const loggerKey contextKey = "logger"

// requestIDHeader is the header used to read and echo the request ID.
const requestIDHeader = "X-Request-ID"

// newRequestID returns a random hex request ID, falling back to "unknown" if
// the system entropy source is unavailable.
func newRequestID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "unknown"
	}
	return hex.EncodeToString(b)
}

// loggerFrom returns the request-scoped logger stored in ctx, or the default
// logger if none is present.
func loggerFrom(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(loggerKey).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}

// loggingMiddleware assigns each request an ID, attaches a request-scoped logger
// to the context, echoes the ID back in the response, and logs one structured
// line per request with the method, path, resulting status, client address, and
// how long it took.
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		requestID := r.Header.Get(requestIDHeader)
		if requestID == "" {
			requestID = newRequestID()
		}
		w.Header().Set(requestIDHeader, requestID)

		logger := slog.With("request_id", requestID)
		r = r.WithContext(context.WithValue(r.Context(), loggerKey, logger))

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		logger.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"remote", r.RemoteAddr,
			"duration", time.Since(start),
		)
	})
}

func todoHandler(cfg Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)

		// Parse the payload JSON, rejecting any unknown fields.
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()

		var payload WebhookTodoPostPayload
		if err := dec.Decode(&payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		// Validate the payload contents against the struct's rules.
		if err := validate.Struct(payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		logger := loggerFrom(r.Context())

		if err := writeTodo(cfg.todoFile, payload); err != nil {
			logger.Error("failed to write todo", "err", err)
			http.Error(w, "failed to write todo", http.StatusInternalServerError)
			return
		}
		logger.Info("todo written", "description", payload.Description, "file", cfg.todoFile)

		checkoutOut, checkoutErr := IssueCommand("git", []string{"checkout", "main"}, cfg.todoPath)
		if checkoutErr != nil {
			logger.Error("failed checkout main", "err", checkoutErr)
			http.Error(w, "failed to checkout main", http.StatusInternalServerError)
			return
		}
		logger.Info(checkoutOut)

		addOut, addErr := IssueCommand("git", []string{"add", "."}, cfg.todoPath)
		if addErr != nil {
			logger.Error("failed to stage todo", "err", addErr)
			http.Error(w, "failed to stage todo", http.StatusInternalServerError)
			return
		}
		logger.Info(addOut)

		commitOut, commitErr := IssueCommand("git", []string{"commit", "-m", "[Automated] To-do creation at " + time.Now().Format("02-01-2006 15:04")}, cfg.todoPath)
		if commitErr != nil {
			logger.Error("failed to commit todo", "err", commitErr)
			http.Error(w, "failed to commit todo", http.StatusInternalServerError)
			return
		}
		logger.Info(commitOut)

		pushOut, pushErr := IssueCommand("git", []string{"push"}, cfg.todoPath)
		if pushErr != nil {
			logger.Error("failed to push", "err", pushErr)
			http.Error(w, "failed to push", http.StatusInternalServerError)
			return
		}
		logger.Info(pushOut)

		w.WriteHeader(http.StatusCreated)
	}
}

func authorize(authToken string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if isValidRequest(r, authToken) {
			h.ServeHTTP(w, r)
			return
		}

		loggerFrom(r.Context()).Warn("unauthorized request", "remote", r.RemoteAddr, "path", r.URL.Path)
		w.WriteHeader(http.StatusUnauthorized)
	}
}

func isValidRequest(r *http.Request, authToken string) bool {
	userToken := r.Header.Get("Authorization")
	expected := "Bearer " + authToken

	// Constant-time comparison avoids leaking the token via timing.
	return subtle.ConstantTimeCompare([]byte(userToken), []byte(expected)) == 1
}

func formatTodo(payload WebhookTodoPostPayload) string {
	var parts []string

	if payload.Priority != "" {
		parts = append(parts, fmt.Sprintf("(%s)", payload.Priority))
	}
	if payload.CreationDate != "" {
		parts = append(parts, payload.CreationDate)
	}
	if payload.Description != "" {
		parts = append(parts, payload.Description)
	}
	for _, c := range payload.Contexts {
		parts = append(parts, "@"+c)
	}
	for _, p := range payload.Projects {
		parts = append(parts, "+"+p)
	}

	keys := make([]string, 0, len(payload.KVs))
	for k := range payload.KVs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s:%s", k, payload.KVs[k]))
	}

	return strings.Join(parts, " ")
}

func writeTodo(path string, payload WebhookTodoPostPayload) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create todo dir: %w", err)
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return fmt.Errorf("open todo file: %w", err)
	}
	defer f.Close()

	if _, err := f.WriteString(formatTodo(payload) + "\n"); err != nil {
		return fmt.Errorf("write todo: %w", err)
	}

	return nil
}

func IssueCommand(command string, args []string, dir string) (string, error) {
	cmd := exec.Command(command, args...)
	cmd.Dir = dir

	out, err := cmd.Output()
	if err != nil {
		return "", err
	}

	return string(out), nil
}

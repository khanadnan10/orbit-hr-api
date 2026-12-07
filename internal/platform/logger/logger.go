package logger

import (
	"io"
	"log/slog"
	"os"
)

// New constructs a structured slog.Logger configured for the given service and environment.
func New(service, env string, level slog.Level) *slog.Logger {
	return NewWithWriter(os.Stdout, service, env, level)
}

// NewWithWriter constructs a structured slog.Logger writing to w.
func NewWithWriter(w io.Writer, service, env string, level slog.Level) *slog.Logger {
	opts := &slog.HandlerOptions{Level: level}

	var handler slog.Handler
	if env == "local" {
		handler = slog.NewTextHandler(w, opts)
	} else {
		handler = slog.NewJSONHandler(w, opts)
	}

	return slog.New(handler).With(
		slog.String("service", service),
		slog.String("env", env),
	)
}

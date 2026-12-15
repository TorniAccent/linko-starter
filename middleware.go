package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"
)

const LogContextKey contextKey = "log_context"

type LogContext struct {
	Username string
	Error    error
}

type spyReadCloser struct {
	io.ReadCloser
	bytesRead int
}

func (r *spyReadCloser) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.bytesRead += n
	return n, err
}

type spyResponseWriter struct {
	http.ResponseWriter
	bytesWritten int
	statusCode   int
}

func (w *spyResponseWriter) Write(p []byte) (int, error) {
	if w.statusCode == 0 {
		w.statusCode = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytesWritten += n
	return n, err
}

func (w *spyResponseWriter) WriteHeader(statusCode int) {
	w.statusCode = statusCode
	w.ResponseWriter.WriteHeader(statusCode)
}

func requestLogger(logger *slog.Logger) func(handler http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			spyReader := &spyReadCloser{ReadCloser: r.Body}
			r.Body = spyReader
			spyWriter := &spyResponseWriter{ResponseWriter: w}
			w = spyWriter

			logCtx := &LogContext{}
			r = r.WithContext(context.WithValue(r.Context(), LogContextKey, logCtx))

			next.ServeHTTP(w, r)

			var userAttr slog.Attr
			username := logCtx.Username
			if username != "" {
				userAttr = slog.String("user", username)
			}

			var errAttr slog.Attr
			err := logCtx.Error
			if err != nil {
				errAttr = slog.GroupAttrs("error", errorAttrs(err)...)
			}

			logger.Info("Served request",
				"request_id", r.Header.Get("X-Request-ID"),
				"method", r.Method,
				"path", r.URL.Path,
				"client_ip", redactIP(r.RemoteAddr),
				"duration", time.Since(start),
				"request_body_bytes", spyReader.bytesRead,
				"response_status", spyWriter.statusCode,
				"response_body_bytes", spyWriter.bytesWritten,
				userAttr,
				errAttr,
			)
		})
	}
}

func requestId() func(handler http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rqId := r.Header.Get("X-Request-ID")
			if rqId == "" {
				rqId = rand.Text()
			}
			w.Header().Set("X-Request-ID", rqId)

			next.ServeHTTP(w, r)
		})
	}
}

func httpError(ctx context.Context, w http.ResponseWriter, status int, err error) {
	if logCtx, ok := ctx.Value(LogContextKey).(*LogContext); ok {
		logCtx.Error = err
	}

	switch status {
	case http.StatusUnauthorized:
		fallthrough
	case http.StatusForbidden:
		fallthrough
	case http.StatusInternalServerError:
		err = errors.New(http.StatusText(status))
	}
	http.Error(w, err.Error(), status)
}

func redactIP(address string) string {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return address
	}

	ip := net.ParseIP(host).To4()
	if ip == nil {
		return address
	}
	return fmt.Sprintf("%d.%d.%d.x", ip[0], ip[1], ip[2])
}

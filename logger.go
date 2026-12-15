package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/lmittmann/tint"
	"github.com/mattn/go-isatty"
	"github.com/natefinch/lumberjack"
	pkgerr "github.com/pkg/errors"

	"boot.dev/linko/internal/linkoerr"
)

const (
	LinkoLogFile = "LINKO_LOG_FILE"
	BufSize      = 8192
)

type closeFunc func() error

func initializeLogger() (*slog.Logger, closeFunc, error) {
	var handlers []slog.Handler

	debugFile := os.Stderr
	enableColor := false
	if isatty.IsTerminal(debugFile.Fd()) || isatty.IsCygwinTerminal(debugFile.Fd()) {
		enableColor = true
	}
	handlers = append(handlers, tint.NewTextHandler(debugFile, &tint.Options{
		Level:       slog.LevelDebug,
		ReplaceAttr: replaceAttr,
		NoColor:     !enableColor,
	}))

	filename := os.Getenv(LinkoLogFile)
	fileWriter := &lumberjack.Logger{
		Filename:   filename,
		MaxSize:    1,
		MaxAge:     28,
		MaxBackups: 10,
		LocalTime:  false,
		Compress:   true,
	}
	cf := func() error {
		return fileWriter.Close()
	}
	handlers = append(handlers, slog.NewJSONHandler(fileWriter, &slog.HandlerOptions{
		ReplaceAttr: replaceAttr,
	}))

	return slog.New(slog.NewMultiHandler(handlers...)), cf, nil
}

type stackTracer interface {
	error
	StackTrace() pkgerr.StackTrace
}

type multiError interface {
	error
	Unwrap() []error
}

func errorAttrs(err error) []slog.Attr {
	attrs := []slog.Attr{
		slog.String("message", err.Error()),
	}
	attrs = append(attrs, linkoerr.Attrs(err)...)

	if stackErr, ok := errors.AsType[stackTracer](err); ok {
		attrs = append(attrs, slog.String("stack_trace", fmt.Sprintf("%+v", stackErr.StackTrace())))
	}
	return attrs
}

var sensitiveKeys = []string{"user", "password", "key", "apikey", "secret", "pin", "creditcardno"}

func replaceAttr(_ []string, a slog.Attr) slog.Attr {
	if slices.Contains(sensitiveKeys, a.Key) {
		return slog.String(a.Key, "[REDACTED]")
	}
	if u, err := url.Parse(a.Value.String()); err == nil && u != nil && u.User != nil {
		obfuscatedUrl := strings.Replace(u.String(), u.User.String(), "[REDACTED]", 1)
		return slog.String(a.Key, obfuscatedUrl)
	}

	if a.Key == "error" {
		err, ok := a.Value.Any().(error)
		if !ok {
			return a
		}

		if me, ok := errors.AsType[multiError](err); ok {
			var attrs []slog.Attr
			for i, se := range me.Unwrap() {
				attrs = append(attrs, slog.GroupAttrs(fmt.Sprintf("error_%d", i+1), errorAttrs(se)...))
			}
			return slog.GroupAttrs("errors", attrs...)
		}

		return slog.GroupAttrs("error", errorAttrs(err)...)
	}
	return a
}

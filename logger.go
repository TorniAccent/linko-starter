package main

import (
	"bufio"
	"errors"
	"log/slog"
	"os"

	pkgerr "github.com/pkg/errors"

	"boot.dev/linko/internal/linkoerr"
)

const (
	LinkoLogFile = "LINKO_LOG_FILE"
	BufSize      = 8192
)

type closeFunc func() error

func initializeLogger() (*slog.Logger, closeFunc, error) {
	debugHandler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level:       slog.LevelDebug,
		ReplaceAttr: replaceAttr,
	})

	var infoHandler slog.Handler
	var file *os.File
	var bufWriter *bufio.Writer
	var fileCreationErr error
	filename := os.Getenv(LinkoLogFile)
	if filename != "" {
		file, fileCreationErr = os.Create(filename)
		if fileCreationErr == nil {
			bufWriter = bufio.NewWriterSize(file, BufSize)
			infoHandler = slog.NewJSONHandler(bufWriter, &slog.HandlerOptions{
				Level:       slog.LevelInfo,
				ReplaceAttr: replaceAttr,
			})
		}
	}

	cf := func() error {
		var err error
		if bufWriter != nil && file != nil {
			bufErr := bufWriter.Flush()
			closeErr := file.Close()
			err = errors.Join(bufErr, closeErr)
		}
		return err
	}

	handler := slog.Handler(debugHandler)
	if infoHandler != nil {
		handler = slog.NewMultiHandler(debugHandler, infoHandler)
	}

	return slog.New(handler), cf, fileCreationErr
}

type stackTracer interface {
	error
	StackTrace() pkgerr.StackTrace
}

func replaceAttr(_ []string, a slog.Attr) slog.Attr {
	if a.Key == "error" {
		err, ok := a.Value.Any().(error)
		if !ok {
			return a
		}

		if stackErr, ok := errors.AsType[stackTracer](err); ok {
			return slog.Group("error", linkoerr.Attrs(err),
				"stack_trace", stackErr.StackTrace(),
			)
		}

		return slog.GroupAttrs("error", linkoerr.Attrs(err)...)
	}
	return a
}

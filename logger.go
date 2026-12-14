package main

import (
	"bufio"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/lmittmann/tint"
	"github.com/mattn/go-isatty"
	pkgerr "github.com/pkg/errors"

	"boot.dev/linko/internal/linkoerr"
)

const (
	LinkoLogFile = "LINKO_LOG_FILE"
	BufSize      = 8192
)

type closeFunc func() error

func initializeLogger() (*slog.Logger, closeFunc, error) {
	debugFile := os.Stderr

	enableColor := false
	if isatty.IsTerminal(debugFile.Fd()) || isatty.IsCygwinTerminal(debugFile.Fd()) {
		enableColor = true
	}

	debugHandler := tint.NewTextHandler(debugFile, &tint.Options{
		Level:       slog.LevelDebug,
		ReplaceAttr: replaceAttr,
		NoColor:     !enableColor,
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

func replaceAttr(_ []string, a slog.Attr) slog.Attr {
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

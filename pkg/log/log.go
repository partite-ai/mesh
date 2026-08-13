package log

import (
	"context"
	"log/slog"
)

type Level = slog.Level
type Attr = slog.Attr
type Logger = slog.Logger

const (
	LevelDebug Level = slog.LevelDebug
	LevelInfo  Level = slog.LevelInfo
	LevelWarn  Level = slog.LevelWarn
	LevelError Level = slog.LevelError
)

var Any = slog.Any
var Bool = slog.Bool
var Duration = slog.Duration
var Float64 = slog.Float64
var Group = slog.Group
var Int = slog.Int
var Int64 = slog.Int64
var String = slog.String
var Time = slog.Time
var Uint64 = slog.Uint64

type loggerKeyType struct{}

var loggerKey = loggerKeyType{}

func WithLogger(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey, logger)
}

func Log(ctx context.Context, level Level, msg string, args ...any) {
	logger, ok := ctx.Value(loggerKey).(*slog.Logger)
	if !ok {
		logger = slog.Default()
	}
	logger.Log(ctx, level, msg, args...)
}

func LogAttrs(ctx context.Context, level Level, msg string, args ...Attr) {
	logger, ok := ctx.Value(loggerKey).(*slog.Logger)
	if !ok {
		logger = slog.Default()
	}
	logger.LogAttrs(ctx, level, msg, args...)
}

func Debug(ctx context.Context, msg string, args ...any) {
	Log(ctx, LevelDebug, msg, args...)
}

func Info(ctx context.Context, msg string, args ...any) {
	Log(ctx, LevelInfo, msg, args...)
}

func Warn(ctx context.Context, msg string, args ...any) {
	Log(ctx, LevelWarn, msg, args...)
}

func Error(ctx context.Context, msg string, args ...any) {
	Log(ctx, LevelError, msg, args...)
}

func Check[T any](v T, err error) CheckedResult[T] {
	return CheckedResult[T]{Value: v, Err: err}
}

type CheckedResult[T any] struct {
	Value T
	Err   error
}

func (r CheckedResult[T]) LogError(ctx context.Context, msg string, extra ...any) (T, error) {
	if r.Err != nil {
		extra = append(extra, "error", r.Err.Error())
		Error(ctx, msg, extra...)
	}
	return r.Value, r.Err
}

func (r CheckedResult[T]) Assert(ctx context.Context, msg string) T {
	if r.Err != nil {
		Error(ctx, msg, "error", r.Err.Error())
		panic(r.Err)
	}
	return r.Value
}

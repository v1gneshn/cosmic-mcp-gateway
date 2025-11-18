package logger

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

var (
	logger *zap.SugaredLogger
)

// contextKey is a custom type for context keys to avoid collisions
type contextKey string

const requestIDKey contextKey = "request_id"

type Config struct {
	LogFile    string
	MaxSize    int  // megabytes
	MaxBackups int  // number of old log files to retain
	MaxAge     int  // days
	Compress   bool // compress old log files
	ConsoleLog bool // also log to console
	DebugLevel bool // enable debug level logging
}

func DefaultConfig() *Config {
	return &Config{
		LogFile:    "mcp-gateway.log",
		MaxSize:    1,     // 1 MB
		MaxBackups: 5,     // keep 5 old log files
		MaxAge:     7,     // keep for 7 days
		Compress:   true,  // compress old logs
		ConsoleLog: true,  // log to console as well
		DebugLevel: false, // info level by default
	}
}

func Initialize(cfg *Config) error {
	if cfg == nil {
		cfg = DefaultConfig()
	}

	// Ensure log directory exists
	logDir := filepath.Dir(cfg.LogFile)
	if logDir != "." && logDir != "" {
		if err := os.MkdirAll(logDir, 0755); err != nil {
			return err
		}
	}

	// Configure log level
	level := zapcore.InfoLevel
	if cfg.DebugLevel {
		level = zapcore.DebugLevel
	}

	// Simple text encoder config for file
	fileEncoderConfig := zapcore.EncoderConfig{
		TimeKey:        "time",
		LevelKey:       "level",
		NameKey:        "logger",
		CallerKey:      "caller",
		MessageKey:     "msg",
		StacktraceKey:  "stacktrace",
		LineEnding:     zapcore.DefaultLineEnding,
		EncodeLevel:    zapcore.CapitalLevelEncoder,
		EncodeTime:     zapcore.TimeEncoderOfLayout("2006-01-02 15:04:05.000"),
		EncodeDuration: zapcore.StringDurationEncoder,
		EncodeCaller:   zapcore.ShortCallerEncoder,
	}

	// Console encoder config
	consoleEncoderConfig := fileEncoderConfig
	consoleEncoderConfig.EncodeTime = zapcore.TimeEncoderOfLayout("15:04:05")

	// File core with rotation
	fileWriter := &lumberjack.Logger{
		Filename:   cfg.LogFile,
		MaxSize:    cfg.MaxSize,
		MaxBackups: cfg.MaxBackups,
		MaxAge:     cfg.MaxAge,
		Compress:   cfg.Compress,
	}

	fileCore := zapcore.NewCore(
		zapcore.NewConsoleEncoder(fileEncoderConfig),
		zapcore.AddSync(fileWriter),
		level,
	)

	cores := []zapcore.Core{fileCore}

	// Console core if enabled (use stderr to avoid interfering with stdout MCP protocol)
	// Only log ERROR and FATAL to stderr to prevent INFO/WARN from being marked as errors by MCP clients
	if cfg.ConsoleLog {
		consoleCore := zapcore.NewCore(
			zapcore.NewConsoleEncoder(consoleEncoderConfig),
			zapcore.AddSync(os.Stderr),
			zapcore.ErrorLevel, // Only ERROR and FATAL go to stderr
		)
		cores = append(cores, consoleCore)
	}

	// Combine cores
	core := zapcore.NewTee(cores...)

	// Create logger without caller info for cleaner output
	zapLogger := zap.New(core)
	logger = zapLogger.Sugar()

	return nil
}

func Close() {
	if logger != nil {
		_ = logger.Sync()
	}
}

// formatMessage creates a consistent message format
func formatMessage(ctx context.Context, format string, args ...interface{}) string {
	message := fmt.Sprintf(format, args...)

	// Extract request ID or trace ID from context if available
	if requestID := ctx.Value(requestIDKey); requestID != nil {
		return fmt.Sprintf("[%v] %s", requestID, message)
	}

	return message
}

// Info logs an info level message
func Info(ctx context.Context, format string, args ...interface{}) {
	if logger != nil {
		logger.Info(formatMessage(ctx, format, args...))
	}
}

// Infof is an alias for Info for compatibility
func Infof(ctx context.Context, format string, args ...interface{}) {
	Info(ctx, format, args...)
}

// Error logs an error level message
func Error(ctx context.Context, format string, args ...interface{}) {
	if logger != nil {
		logger.Error(formatMessage(ctx, format, args...))
	}
}

// Errorf is an alias for Error for compatibility
func Errorf(ctx context.Context, format string, args ...interface{}) {
	Error(ctx, format, args...)
}

// Debug logs a debug level message
func Debug(ctx context.Context, format string, args ...interface{}) {
	if logger != nil {
		logger.Debug(formatMessage(ctx, format, args...))
	}
}

// Debugf is an alias for Debug for compatibility
func Debugf(ctx context.Context, format string, args ...interface{}) {
	Debug(ctx, format, args...)
}

// Warn logs a warning level message
func Warn(ctx context.Context, format string, args ...interface{}) {
	if logger != nil {
		logger.Warn(formatMessage(ctx, format, args...))
	}
}

// Warnf is an alias for Warn for compatibility
func Warnf(ctx context.Context, format string, args ...interface{}) {
	Warn(ctx, format, args...)
}

// Fatal logs a fatal level message and exits the program
func Fatal(ctx context.Context, format string, args ...interface{}) {
	if logger != nil {
		logger.Fatal(formatMessage(ctx, format, args...))
	}
	os.Exit(1)
}

// Fatalf is an alias for Fatal for compatibility
func Fatalf(ctx context.Context, format string, args ...interface{}) {
	Fatal(ctx, format, args...)
}

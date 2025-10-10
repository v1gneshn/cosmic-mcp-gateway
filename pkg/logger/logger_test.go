package logger

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoggerInitialization(t *testing.T) {
	// Create temp directory for test logs
	tempDir, err := os.MkdirTemp("", "logger-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	logFile := filepath.Join(tempDir, "test.log")

	config := &Config{
		LogFile:    logFile,
		MaxSize:    1,
		MaxBackups: 3,
		MaxAge:     1,
		Compress:   false,
		ConsoleLog: false,
		DebugLevel: true,
	}

	err = Initialize(config)
	if err != nil {
		t.Fatalf("Failed to initialize logger: %v", err)
	}
	defer Close()

	// Test that the logger was initialized
	if logger == nil {
		t.Error("Logger was not initialized")
	}

	// Test logging
	ctx := context.Background()
	Info(ctx, "Test info message")
	Debug(ctx, "Test debug message")
	Warn(ctx, "Test warning message")
	Error(ctx, "Test error message")

	// Give some time for the log to be written
	time.Sleep(100 * time.Millisecond)

	// Check that log file was created and contains content
	content, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("Failed to read log file: %v", err)
	}

	logContent := string(content)
	if !strings.Contains(logContent, "Test info message") {
		t.Error("Info message not found in log")
	}
	if !strings.Contains(logContent, "Test debug message") {
		t.Error("Debug message not found in log")
	}
	if !strings.Contains(logContent, "Test warning message") {
		t.Error("Warning message not found in log")
	}
	if !strings.Contains(logContent, "Test error message") {
		t.Error("Error message not found in log")
	}
}

func TestLoggerWithoutInitialization(t *testing.T) {
	// Reset logger to nil to test behavior without initialization
	logger = nil

	ctx := context.Background()

	// These should not panic
	Info(ctx, "Test message")
	Debug(ctx, "Test message")
	Warn(ctx, "Test message")
	Error(ctx, "Test message")
}

func TestDefaultConfig(t *testing.T) {
	config := DefaultConfig()

	if config.LogFile != "mcp-gateway.log" {
		t.Errorf("Expected default log file 'mcp-gateway.log', got '%s'", config.LogFile)
	}
	if config.MaxSize != 1 {
		t.Errorf("Expected default max size 1, got %d", config.MaxSize)
	}
	if config.MaxBackups != 5 {
		t.Errorf("Expected default max backups 5, got %d", config.MaxBackups)
	}
	if config.MaxAge != 7 {
		t.Errorf("Expected default max age 7, got %d", config.MaxAge)
	}
	if !config.Compress {
		t.Error("Expected default compress to be true")
	}
	if !config.ConsoleLog {
		t.Error("Expected default console log to be true")
	}
	if config.DebugLevel {
		t.Error("Expected default debug level to be false")
	}
}

func TestInitializeWithNilConfig(t *testing.T) {
	err := Initialize(nil)
	if err != nil {
		t.Fatalf("Initialize with nil config should not fail: %v", err)
	}
	defer Close()

	if logger == nil {
		t.Error("Logger should be initialized with default config")
	}
}

func TestLoggerFormattingWithContext(t *testing.T) {
	// Create temp directory for test logs
	tempDir, err := os.MkdirTemp("", "logger-format-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	logFile := filepath.Join(tempDir, "format-test.log")

	config := &Config{
		LogFile:    logFile,
		ConsoleLog: false,
		DebugLevel: true,
	}

	err = Initialize(config)
	if err != nil {
		t.Fatalf("Failed to initialize logger: %v", err)
	}
	defer Close()

	// Test with regular context
	ctx := context.Background()
	Info(ctx, "Regular message: %s", "test")

	// Test with context containing request ID
	ctxWithID := context.WithValue(ctx, requestIDKey, "req-123")
	Info(ctxWithID, "Message with request ID: %s", "test")

	// Give some time for the log to be written
	time.Sleep(100 * time.Millisecond)

	// Check log content
	content, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("Failed to read log file: %v", err)
	}

	logContent := string(content)
	if !strings.Contains(logContent, "Regular message: test") {
		t.Error("Regular message not found in log")
	}
	if !strings.Contains(logContent, "[req-123] Message with request ID: test") {
		t.Error("Message with request ID not formatted correctly")
	}
}

func TestAllLogLevels(t *testing.T) {
	// Create temp directory for test logs
	tempDir, err := os.MkdirTemp("", "logger-levels-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	logFile := filepath.Join(tempDir, "levels-test.log")

	config := &Config{
		LogFile:    logFile,
		ConsoleLog: false,
		DebugLevel: true,
	}

	err = Initialize(config)
	if err != nil {
		t.Fatalf("Failed to initialize logger: %v", err)
	}
	defer Close()

	ctx := context.Background()

	// Test all log levels and their aliases
	Info(ctx, "Info message")
	Infof(ctx, "Infof message: %s", "test")
	Debug(ctx, "Debug message")
	Debugf(ctx, "Debugf message: %s", "test")
	Warn(ctx, "Warn message")
	Warnf(ctx, "Warnf message: %s", "test")
	Error(ctx, "Error message")
	Errorf(ctx, "Errorf message: %s", "test")

	// Give some time for the log to be written
	time.Sleep(100 * time.Millisecond)

	// Check log content
	content, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("Failed to read log file: %v", err)
	}

	logContent := string(content)
	expectedMessages := []string{
		"Info message",
		"Infof message: test",
		"Debug message",
		"Debugf message: test",
		"Warn message",
		"Warnf message: test",
		"Error message",
		"Errorf message: test",
	}

	for _, expected := range expectedMessages {
		if !strings.Contains(logContent, expected) {
			t.Errorf("Expected message '%s' not found in log", expected)
		}
	}
}

func TestLoggerWithoutDebugLevel(t *testing.T) {
	// Create temp directory for test logs
	tempDir, err := os.MkdirTemp("", "logger-no-debug-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	logFile := filepath.Join(tempDir, "no-debug-test.log")

	config := &Config{
		LogFile:    logFile,
		ConsoleLog: false,
		DebugLevel: false, // Debug disabled
	}

	err = Initialize(config)
	if err != nil {
		t.Fatalf("Failed to initialize logger: %v", err)
	}
	defer Close()

	ctx := context.Background()

	Info(ctx, "Info message")
	Debug(ctx, "Debug message") // This should not appear
	Warn(ctx, "Warn message")
	Error(ctx, "Error message")

	// Give some time for the log to be written
	time.Sleep(100 * time.Millisecond)

	// Check log content
	content, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("Failed to read log file: %v", err)
	}

	logContent := string(content)
	if !strings.Contains(logContent, "Info message") {
		t.Error("Info message not found in log")
	}
	if strings.Contains(logContent, "Debug message") {
		t.Error("Debug message should not appear when debug level is disabled")
	}
	if !strings.Contains(logContent, "Warn message") {
		t.Error("Warn message not found in log")
	}
	if !strings.Contains(logContent, "Error message") {
		t.Error("Error message not found in log")
	}
}

func TestClose(t *testing.T) {
	// Initialize logger
	config := DefaultConfig()
	err := Initialize(config)
	if err != nil {
		t.Fatalf("Failed to initialize logger: %v", err)
	}

	// Test close
	Close()

	// Multiple closes should not panic
	Close()
	Close()
}

// BenchmarkLogging benchmarks logging performance
func BenchmarkLogging(b *testing.B) {
	// Create temp directory for test logs
	tempDir, err := os.MkdirTemp("", "logger-bench-*")
	if err != nil {
		b.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	logFile := filepath.Join(tempDir, "bench.log")

	config := &Config{
		LogFile:    logFile,
		ConsoleLog: false,
		DebugLevel: true,
	}

	err = Initialize(config)
	if err != nil {
		b.Fatalf("Failed to initialize logger: %v", err)
	}
	defer Close()

	ctx := context.Background()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			Info(ctx, "Benchmark message: %d", 42)
		}
	})
}

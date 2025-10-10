# Variables
BINARY_NAME=mcp-gateway
MODULE_NAME=github.com/okulis/cosmic-mcp-gateway

# Version variables (semver format)
MAJOR_VERSION=1
MINOR_VERSION=0
PATCH_VERSION=12
BUILD_ENV?=dev
BUILD_NUMBER?=02
COMMIT=$(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
VERSION=$(MAJOR_VERSION).$(MINOR_VERSION).$(PATCH_VERSION)-$(BUILD_ENV)-$(BUILD_NUMBER)-$(COMMIT)
DATE=$(shell date -u '+%Y-%m-%d %H:%M:%S')

# Build flags
LDFLAGS=-ldflags "-s -w \
	-X 'main.Version=${VERSION}' \
	-X 'main.Commit=${COMMIT}' \
	-X 'main.BuildDate=${DATE}' \
	-X 'main.BuildEnv=${BUILD_ENV}'"
BUILD_DIR=build
CMD_DIR=cmd/mcp-gateway

# Go parameters
GOCMD=go
GOBUILD=$(GOCMD) build
GOCLEAN=$(GOCMD) clean
GOTEST=$(GOCMD) test
GOGET=$(GOCMD) get
GOMOD=$(GOCMD) mod
GOGENERATE=$(GOCMD) generate

# Mockery tool
MOCKERY=mockery

# OS/Arch detection
UNAME_S := $(shell uname -s)
UNAME_M := $(shell uname -m)

ifeq ($(UNAME_S),Linux)
	GOOS=linux
endif
ifeq ($(UNAME_S),Darwin)
	GOOS=darwin
endif
ifeq ($(UNAME_M),x86_64)
	GOARCH=amd64
endif
ifeq ($(UNAME_M),arm64)
	GOARCH=arm64
endif

# Default target
.DEFAULT_GOAL := build

# Module management
.PHONY: check-mod
check-mod:
	@if [ ! -f go.mod ]; then \
		echo "Initializing Go module..."; \
		$(GOCMD) mod init ${MODULE_NAME}; \
	fi
	@echo "Tidying dependencies..."
	@if [ -d pkg/mocks ]; then \
		$(GOMOD) tidy; \
	else \
		echo "Mocks not generated yet, skipping tidy..."; \
	fi

.PHONY: vendor
vendor: check-mod
	@echo "Creating vendor directory..."
	@$(GOMOD) vendor

.PHONY: vendor-clean
vendor-clean:
	@echo "Cleaning vendor directory..."
	@rm -rf vendor

# Mock generation targets
.PHONY: install-mockery
install-mockery:
	@echo "Installing mockery..."
	@if ! command -v mockery > /dev/null; then \
		$(GOCMD) install github.com/vektra/mockery/v2@latest; \
		echo "✓ Mockery installed"; \
	else \
		echo "✓ Mockery already installed"; \
	fi

.PHONY: generate-mocks
generate-mocks: vendor-clean install-mockery
	@echo "Generating mocks..."
	@PATH="$(PATH):$(shell go env GOPATH)/bin:$(HOME)/go/bin" $(GOGENERATE) ./pkg/interfaces/...
	@echo "Tidying dependencies after mock generation..."
	@$(GOMOD) tidy
	@echo "✓ Mocks generated in pkg/mocks/"

.PHONY: clean-mocks
clean-mocks:
	@echo "Cleaning generated mocks..."
	@rm -rf pkg/mocks
	@echo "✓ Mocks cleaned"

# Build targets
.PHONY: all
all: clean generate-mocks tests build-all

.PHONY: build
build: check-mod generate-mocks vendor
	@echo "Building ${BINARY_NAME} for ${GOOS}/${GOARCH}..."
	@mkdir -p ${BUILD_DIR}
	@$(GOBUILD) ${LDFLAGS} -o ${BUILD_DIR}/${BINARY_NAME} ./${CMD_DIR}
	@echo "Build complete: ${BUILD_DIR}/${BINARY_NAME}"

.PHONY: build-all
build-all: build-darwin-amd64 build-darwin-arm64 build-linux-amd64 build-linux-arm64 build-windows-amd64

.PHONY: build-darwin-amd64
build-darwin-amd64: generate-mocks check-mod vendor
	@echo "Building for Darwin/AMD64..."
	@mkdir -p ${BUILD_DIR}/darwin-amd64
	@GOOS=darwin GOARCH=amd64 $(GOBUILD) ${LDFLAGS} -o ${BUILD_DIR}/darwin-amd64/${BINARY_NAME} ./${CMD_DIR}
	@echo "✓ Darwin/AMD64 build complete"

.PHONY: build-darwin-arm64
build-darwin-arm64: generate-mocks check-mod vendor
	@echo "Building for Darwin/ARM64 (Apple Silicon)..."
	@mkdir -p ${BUILD_DIR}/darwin-arm64
	@GOOS=darwin GOARCH=arm64 $(GOBUILD) ${LDFLAGS} -o ${BUILD_DIR}/darwin-arm64/${BINARY_NAME} ./${CMD_DIR}
	@echo "✓ Darwin/ARM64 build complete"

.PHONY: build-linux-amd64
build-linux-amd64: generate-mocks check-mod vendor
	@echo "Building for Linux/AMD64..."
	@mkdir -p ${BUILD_DIR}/linux-amd64
	@GOOS=linux GOARCH=amd64 $(GOBUILD) ${LDFLAGS} -o ${BUILD_DIR}/linux-amd64/${BINARY_NAME} ./${CMD_DIR}
	@echo "✓ Linux/AMD64 build complete"

.PHONY: build-linux-arm64
build-linux-arm64: generate-mocks check-mod vendor
	@echo "Building for Linux/ARM64..."
	@mkdir -p ${BUILD_DIR}/linux-arm64
	@GOOS=linux GOARCH=arm64 $(GOBUILD) ${LDFLAGS} -o ${BUILD_DIR}/linux-arm64/${BINARY_NAME} ./${CMD_DIR}
	@echo "✓ Linux/ARM64 build complete"

.PHONY: build-windows-amd64
build-windows-amd64: generate-mocks check-mod vendor
	@echo "Building for Windows/AMD64..."
	@mkdir -p ${BUILD_DIR}/windows-amd64
	@GOOS=windows GOARCH=amd64 $(GOBUILD) ${LDFLAGS} -o ${BUILD_DIR}/windows-amd64/${BINARY_NAME}.exe ./${CMD_DIR}
	@echo "✓ Windows/AMD64 build complete"

# Development targets
.PHONY: run
run: check-mod
	@$(GOCMD) run ./${CMD_DIR}

.PHONY: version
version:
	@echo "Version: ${VERSION}"
	@echo "Commit: ${COMMIT}"
	@echo "Date: ${DATE}"

.PHONY: tests
tests: generate-mocks check-mod vendor
	@echo "Running all tests..."
	@$(GOTEST) -v ./...
	@echo ""
	@echo "Running tests with race detection..."
	@$(GOTEST) -v -race ./...
	@echo ""
	@echo "Running tests with coverage..."
	@$(GOTEST) -v -coverprofile=coverage.out ./...
	@echo ""
	@echo "Generating coverage reports..."
	@$(GOCMD) tool cover -html=coverage.out -o coverage.html
	@echo ""
	@echo "=== COVERAGE REPORT ==="
	@$(GOCMD) tool cover -func=coverage.out
	@echo ""
	@echo "=== COVERAGE SUMMARY ==="
	@$(GOCMD) tool cover -func=coverage.out | grep total | awk '{printf "Total Coverage: %s\n", $$3}'
	@echo ""
	@echo "Running benchmarks..."
	@$(GOTEST) -v -bench=. -benchmem ./...
	@echo ""
	@echo "✓ All tests completed"
	@echo "✓ Coverage report generated: coverage.html"
	@echo "✓ Coverage summary displayed above"

.PHONY: fmt
fmt:
	@echo "Formatting code..."
	@$(GOCMD) fmt ./...

.PHONY: lint
lint:
	@echo "Running linter..."
	@if command -v golangci-lint > /dev/null; then \
		golangci-lint run; \
	else \
		echo "golangci-lint not installed. Install it with:"; \
		echo "  go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest"; \
	fi

.PHONY: vet
vet:
	@echo "Running go vet..."
	@$(GOCMD) vet ./...

# Dependency management
.PHONY: deps
deps:
	@echo "Downloading dependencies..."
	@$(GOMOD) download

# Clean targets
.PHONY: clean
clean:
	@echo "Cleaning..."
	@$(GOCLEAN)
	@rm -rf ${BUILD_DIR}
	@rm -f coverage.out coverage.html
	@rm -rf pkg/mocks
	@rm -rf vendor
	@echo "Clean complete"

# Install target
.PHONY: install
install: build
	@echo "Installing ${BINARY_NAME}..."
	@cp ${BUILD_DIR}/${BINARY_NAME} $(GOPATH)/bin/
	@echo "Installation complete"

# Uninstall target
.PHONY: uninstall
uninstall:
	@echo "Uninstalling ${BINARY_NAME}..."
	@rm -f $(GOPATH)/bin/${BINARY_NAME}
	@echo "Uninstall complete"

# Docker targets
.PHONY: docker-build
docker-build:
	@echo "Building Docker image..."
	@docker build -t ${BINARY_NAME}:${VERSION} .
	@echo "Docker build complete"

# Release targets
.PHONY: release
release: clean build-all
	@echo "Creating release archives..."
	@mkdir -p ${BUILD_DIR}/releases
	@cd ${BUILD_DIR}/darwin-amd64 && tar -czf ../releases/${BINARY_NAME}-${VERSION}-darwin-amd64.tar.gz ${BINARY_NAME}
	@cd ${BUILD_DIR}/darwin-arm64 && tar -czf ../releases/${BINARY_NAME}-${VERSION}-darwin-arm64.tar.gz ${BINARY_NAME}
	@cd ${BUILD_DIR}/linux-amd64 && tar -czf ../releases/${BINARY_NAME}-${VERSION}-linux-amd64.tar.gz ${BINARY_NAME}
	@cd ${BUILD_DIR}/linux-arm64 && tar -czf ../releases/${BINARY_NAME}-${VERSION}-linux-arm64.tar.gz ${BINARY_NAME}
	@cd ${BUILD_DIR}/windows-amd64 && zip -q ../releases/${BINARY_NAME}-${VERSION}-windows-amd64.zip ${BINARY_NAME}.exe
	@echo "Release archives created in ${BUILD_DIR}/releases/"

# Help target
.PHONY: help
help:
	@echo "MCP Gateway Makefile"
	@echo ""
	@echo "Usage:"
	@echo "  make [target]"
	@echo ""
	@echo "Module management:"
	@echo "  check-mod          Initialize, tidy, and vendor Go modules (auto-run)"
	@echo ""
	@echo "Build targets:"
	@echo "  build              Build for current OS/architecture"
	@echo "  build-all          Build for all supported platforms"
	@echo "  build-darwin-amd64 Build for macOS (Intel)"
	@echo "  build-darwin-arm64 Build for macOS (Apple Silicon)"
	@echo "  build-linux-amd64  Build for Linux (x86_64)"
	@echo "  build-linux-arm64  Build for Linux (ARM64)"
	@echo "  build-windows-amd64 Build for Windows (x86_64)"
	@echo ""
	@echo "Mock generation targets:"
	@echo "  install-mockery    Install mockery tool"
	@echo "  generate-mocks     Generate mocks from interfaces"
	@echo "  clean-mocks        Remove generated mocks"
	@echo ""
	@echo "Development targets:"
	@echo "  run                Run the application"
	@echo "  tests              Run all tests (unit, race, coverage, benchmarks)"
	@echo "  fmt                Format code"
	@echo "  lint               Run linter"
	@echo "  vet                Run go vet"
	@echo ""
	@echo "Dependency targets:"
	@echo "  deps               Download dependencies"
	@echo ""
	@echo "Other targets:"
	@echo "  clean              Remove build artifacts"
	@echo "  install            Install binary to GOPATH/bin"
	@echo "  uninstall          Remove binary from GOPATH/bin"
	@echo "  docker-build       Build Docker image"
	@echo "  release            Create release archives"
	@echo "  help               Show this help message"
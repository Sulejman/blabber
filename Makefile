.PHONY: build install setup clean test run uninstall deps

BINARY_NAME=blabberd
BUILD_DIR=bin
GO=go

# Enable CGO for sherpa-onnx native bindings
export CGO_ENABLED=1

# Build the daemon
build: deps
	@echo "Building $(BINARY_NAME) with native TTS..."
	@mkdir -p $(BUILD_DIR)
	$(GO) build -ldflags "-s -w" -o $(BUILD_DIR)/$(BINARY_NAME) ./cmd/blabberd
	@echo "Built: $(BUILD_DIR)/$(BINARY_NAME)"

# Download dependencies
deps:
	@echo "Downloading dependencies..."
	$(GO) mod download
	$(GO) mod tidy

# Install to user bin
install: build
	@echo "Installing $(BINARY_NAME) to ~/.local/bin..."
	@mkdir -p ~/.local/bin
	@cp $(BUILD_DIR)/$(BINARY_NAME) ~/.local/bin/
	@chmod +x ~/.local/bin/$(BINARY_NAME)
	@echo ""
	@echo "✓ Installed! Make sure ~/.local/bin is in your PATH:"
	@echo "  export PATH=\"\$$HOME/.local/bin:\$$PATH\""
	@echo ""
	@echo "Run 'blabberd --setup' to download the TTS model"
	@echo "Then 'blabberd' to start watching your project"

# Setup TTS (downloads Kokoro model)
setup: install
	@echo "Setting up TTS..."
	~/.local/bin/$(BINARY_NAME) --setup

# Run in current directory (for development)
run: build
	@echo "Running daemon..."
	./$(BUILD_DIR)/$(BINARY_NAME) --debug --dir .

# Run with debug logging
debug: build
	./$(BUILD_DIR)/$(BINARY_NAME) --debug --dir .

# Clean build artifacts
clean:
	@rm -rf $(BUILD_DIR)
	@echo "Cleaned."

# Run tests
test:
	$(GO) test -v ./...

# Uninstall (removes binary and models)
uninstall:
	@rm -f ~/.local/bin/$(BINARY_NAME)
	@rm -rf ~/.local/share/kokoro
	@rm -rf ~/.local/share/blabber
	@echo "Uninstalled."

# Show binary size
size: build
	@echo "Binary size:"
	@ls -lh $(BUILD_DIR)/$(BINARY_NAME)

# Build for release (optimized)
release:
	@echo "Building release version..."
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=1 $(GO) build -ldflags "-s -w" -trimpath -o $(BUILD_DIR)/$(BINARY_NAME) ./cmd/blabberd
	@echo "Release built: $(BUILD_DIR)/$(BINARY_NAME)"
	@ls -lh $(BUILD_DIR)/$(BINARY_NAME)

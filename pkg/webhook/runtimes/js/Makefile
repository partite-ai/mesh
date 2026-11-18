# Builds ../script-webhook-handler-js.wasm.zst: QuickJS through rquickjs
# (src/), built for wasm32-unknown-unknown so it imports nothing from WASI,
# made a component with wasm-tools, and snapshotted with Wizer after the
# runtime starts.
#
# Needs rustup with the wasm32-unknown-unknown target, wasm-tools, npm (to
# bundle the buffer package), curl and zstd. QuickJS is C, so the build also
# needs a clang that targets wasm: wasi-sdk's, which is downloaded into
# CACHE_DIR.

CACHE_DIR        ?= $(HOME)/.cache/partite/webhook-js
WASI_SDK_VERSION := 33

UNAME_S := $(shell uname -s)
UNAME_M := $(shell uname -m)
ifeq ($(UNAME_S),Darwin)
  WASI_SDK_OS := macos
else
  WASI_SDK_OS := linux
endif
ifeq ($(UNAME_M),x86_64)
  WASI_SDK_ARCH := x86_64
else
  WASI_SDK_ARCH := arm64
endif
WASI_SDK_NAME := wasi-sdk-$(WASI_SDK_VERSION).0-$(WASI_SDK_ARCH)-$(WASI_SDK_OS)
WASI_SDK_PATH ?= $(CACHE_DIR)/$(WASI_SDK_NAME)

SNAPSHOT_TOOL := ../snapshot/target/release/webhook-runtime-snapshot
CORE_MODULE   := target/wasm32-unknown-unknown/release/script_webhook_handler_js.wasm
UNSNAPSHOTTED := build/script-webhook-handler-js.unsnapshotted.wasm
COMPONENT     := build/script-webhook-handler-js.wasm
OUT           := ../script-webhook-handler-js.wasm.zst

.PHONY: all clean

all: $(OUT)

$(WASI_SDK_PATH)/bin/clang:
	@mkdir -p $(CACHE_DIR)
	curl -fsSL -o $(CACHE_DIR)/$(WASI_SDK_NAME).tar.gz \
	  https://github.com/WebAssembly/wasi-sdk/releases/download/wasi-sdk-$(WASI_SDK_VERSION)/$(WASI_SDK_NAME).tar.gz
	tar -xzf $(CACHE_DIR)/$(WASI_SDK_NAME).tar.gz -C $(CACHE_DIR)
	rm $(CACHE_DIR)/$(WASI_SDK_NAME).tar.gz

build/wit/world.wit: wit/world.wit ../../wit/webhook.wit
	rm -rf build/wit
	mkdir -p build/wit/deps/webhook
	cp wit/world.wit build/wit/
	cp ../../wit/webhook.wit build/wit/deps/webhook/

node_modules/.bin/esbuild: package.json package-lock.json
	npm ci --silent
	touch $@

build/buffer.js: buffer_entry.js node_modules/.bin/esbuild
	@mkdir -p build
	node_modules/.bin/esbuild buffer_entry.js --bundle --minify --format=esm --log-level=warning --outfile=$@

$(CORE_MODULE): Cargo.toml Cargo.lock $(wildcard src/*) build/wit/world.wit build/buffer.js $(WASI_SDK_PATH)/bin/clang
	CC_wasm32_unknown_unknown=$(WASI_SDK_PATH)/bin/clang AR_wasm32_unknown_unknown=$(WASI_SDK_PATH)/bin/ar \
	  cargo build --target wasm32-unknown-unknown --release

$(UNSNAPSHOTTED): $(CORE_MODULE)
	wasm-tools component new $< -o $@

$(SNAPSHOT_TOOL): ../snapshot/Cargo.toml ../snapshot/src/main.rs
	cd ../snapshot && cargo build --release

$(COMPONENT): $(UNSNAPSHOTTED) $(SNAPSHOT_TOOL)
	$(SNAPSHOT_TOOL) $(UNSNAPSHOTTED) $@

$(OUT): $(COMPONENT)
	zstd -19 -f $< -o $@

clean:
	rm -rf build target node_modules

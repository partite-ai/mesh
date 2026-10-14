# Builds ../script-webhook-handler-js.wasm.zst: QuickJS through rquickjs
# (src/), snapshotted with Wizer after the runtime starts.
#
# Needs rustup with the wasm32-wasip2 target, npm (to bundle the buffer
# package), curl and zstd. QuickJS is C, so the build also needs wasi-sdk,
# which is downloaded into CACHE_DIR.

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
UNSNAPSHOTTED := target/wasm32-wasip2/release/script_webhook_handler_js.wasm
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

$(UNSNAPSHOTTED): Cargo.toml Cargo.lock $(wildcard src/*) build/wit/world.wit build/buffer.js $(WASI_SDK_PATH)/bin/clang
	WASI_SDK_PATH=$(WASI_SDK_PATH) cargo build --target wasm32-wasip2 --release

$(SNAPSHOT_TOOL): ../snapshot/Cargo.toml ../snapshot/src/main.rs
	cd ../snapshot && cargo build --release

$(COMPONENT): $(UNSNAPSHOTTED) $(SNAPSHOT_TOOL)
	$(SNAPSHOT_TOOL) $(UNSNAPSHOTTED) $@

$(OUT): $(COMPONENT)
	zstd -19 -f $< -o $@

clean:
	rm -rf build target node_modules

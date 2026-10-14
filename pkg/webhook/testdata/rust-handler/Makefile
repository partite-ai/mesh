# Builds ../rust-handler.wasm. Needs rustup with the wasm32-wasip2 target.
../rust-handler.wasm: src/lib.rs Cargo.toml ../../wit/webhook.wit
	cargo build --target wasm32-wasip2 --release
	cp target/wasm32-wasip2/release/rust_handler.wasm $@

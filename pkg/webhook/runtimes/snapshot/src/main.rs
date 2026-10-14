//! Snapshots the javascript webhook runtime with Wizer.
//!
//! Usage: webhook-runtime-snapshot <input.wasm> <output.wasm>
//!
//! The runtime's wizer-initialize export starts the runtime. Calls to
//! partite:webhook/types trap: init must not touch a request.

use wasmtime::error::Context as _;
use wasmtime::{Result, bail};
use wasmtime::component::types::ComponentItem;
use wasmtime::component::{Component, Linker, ResourceTable, ResourceType};
use wasmtime::{Config, Engine, Store};
use wasmtime_wasi::{WasiCtx, WasiCtxBuilder, WasiCtxView, WasiView};
use wasmtime_wizer::Wizer;

const TYPES_INTERFACE: &str = "partite:webhook/types@0.1.0";

struct Host {
    table: ResourceTable,
    wasi: WasiCtx,
}

impl WasiView for Host {
    fn ctx(&mut self) -> WasiCtxView<'_> {
        WasiCtxView {
            ctx: &mut self.wasi,
            table: &mut self.table,
        }
    }
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<()> {
    let args: Vec<String> = std::env::args().collect();
    let [_, input, output] = args.as_slice() else {
        bail!("usage: webhook-runtime-snapshot <input.wasm> <output.wasm>");
    };
    let wasm = std::fs::read(input).with_context(|| format!("read {input}"))?;

    let mut config = Config::new();
    config.wasm_component_model(true);
    let engine = Engine::new(&config)?;

    let wasi = WasiCtxBuilder::new().inherit_stdout().inherit_stderr().build();
    let mut store = Store::new(
        &engine,
        Host {
            table: ResourceTable::new(),
            wasi,
        },
    );

    let mut wizer = Wizer::new();
    wizer.init_func("wizer-initialize");
    // Removing the init export corrupts the component, so it stays.
    wizer.keep_init_func(true);

    let snapshot = wizer
        .run_component(&mut store, &wasm, async |store: &mut Store<Host>, component: &Component| {
            let mut linker: Linker<Host> = Linker::new(store.engine());
            wasmtime_wasi::p2::add_to_linker_async(&mut linker)?;
            define_types_as_traps(&mut linker, component)?;
            linker.instantiate_async(store, component).await
        })
        .await?;

    std::fs::write(output, &snapshot).with_context(|| format!("write {output}"))?;
    eprintln!("snapshot: {} -> {} bytes", wasm.len(), snapshot.len());
    Ok(())
}

/// Defines every function in partite:webhook/types as a trap. Only this
/// interface is stubbed: Linker::define_unknown_imports_as_traps would also
/// shadow WASI imports whose version differs from wasmtime-wasi's.
fn define_types_as_traps(linker: &mut Linker<Host>, component: &Component) -> Result<()> {
    let engine = linker.engine().clone();
    for (name, item) in component.component_type().imports(&engine) {
        if name != TYPES_INTERFACE {
            continue;
        }
        let ComponentItem::ComponentInstance(instance_type) = item.ty else {
            bail!("{TYPES_INTERFACE} is not an instance import");
        };
        let mut instance = linker.instance(name)?;
        for (export_name, export) in instance_type.exports(&engine) {
            match export.ty {
                ComponentItem::Resource(_) => {
                    instance.resource(export_name, ResourceType::host::<()>(), |_, _| Ok(()))?;
                }
                ComponentItem::ComponentFunc(_) => {
                    let func_name = format!("{TYPES_INTERFACE}#{export_name}");
                    instance.func_new(export_name, move |_, _, _, _| {
                        bail!("{func_name} was called during snapshot init")
                    })?;
                }
                _ => {}
            }
        }
    }
    Ok(())
}

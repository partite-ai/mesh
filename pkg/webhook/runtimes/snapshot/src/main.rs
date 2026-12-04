//! Snapshots the javascript webhook runtime with Wizer.
//!
//! Usage: webhook-runtime-snapshot <input.wasm> <output.wasm>
//!
//! The runtime's wizer-initialize export starts the runtime. It imports only
//! partite:webhook/types. Starting QuickJS reads the clock, so
//! unix-time-micros gives the time; every other function traps, since init
//! must not touch a request.

use wasmtime::error::Context as _;
use wasmtime::{Result, bail};
use wasmtime::component::types::ComponentItem;
use wasmtime::component::{Component, Linker, ResourceType};
use wasmtime::{Config, Engine, Store};
use wasmtime_wizer::Wizer;

const TYPES_INTERFACE: &str = "partite:webhook/types@0.1.0";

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

    let mut store = Store::new(&engine, ());

    let mut wizer = Wizer::new();
    wizer.init_func("wizer-initialize");
    // Removing the init export corrupts the component, so it stays.
    wizer.keep_init_func(true);

    let (snapshot, _) = wizer
        .run_component(&mut store, &wasm, async |store: &mut Store<()>, component: &Component| {
            let mut linker: Linker<()> = Linker::new(store.engine());
            define_types(&mut linker, component)?;
            linker.instantiate_async(store, component).await
        })
        .await?;

    std::fs::write(output, &snapshot).with_context(|| format!("write {output}"))?;
    eprintln!("snapshot: {} -> {} bytes", wasm.len(), snapshot.len());
    Ok(())
}

/// Defines partite:webhook/types: unix-time-micros gives the time, and every
/// other function traps.
fn define_types(linker: &mut Linker<()>, component: &Component) -> Result<()> {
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
                ComponentItem::ComponentFunc(_) if export_name == "unix-time-micros" => {
                    instance.func_wrap(export_name, |_, (): ()| {
                        let now = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH)?;
                        Ok((now.as_micros() as u64,))
                    })?;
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

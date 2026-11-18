// The javascript webhook runtime: QuickJS through rquickjs, with the
// globals in prelude.js and the request, config and secrets objects in
// request.rs.
//
// The host reuses an instance by copying its starting memory back after
// each request, so the runtime must keep no state outside its memory. It is
// built for wasm32-unknown-unknown and imports only the types interface:
// console output, the clock and randomness all come from there.

use std::cell::RefCell;
use std::rc::Rc;

use rquickjs::convert::Coerced;
use rquickjs::loader::{BuiltinLoader, BuiltinResolver};
use rquickjs::{CatchResultExt, CaughtError, Class, Context, Ctx, Exception, Function, Module, Persistent, Runtime, Value};

mod libc_alloc;
mod natives;
mod request;

#[global_allocator]
static ALLOCATOR: libc_alloc::LibcAlloc = libc_alloc::LibcAlloc;

// The most stack QuickJS may use, of the 1 MB the module has. Past it a
// script gets a RangeError. Without a limit it would run off the end of the
// stack and trap.
const MAX_STACK_BYTES: usize = 256 * 1024;

mod bindings {
    wit_bindgen::generate!({
        path: "build/wit",
        world: "partite:webhook-js/script-webhook-handler",
        generate_all,
    });
}

use bindings::exports::partite::webhook::{handler, script};
use bindings::partite::webhook::types;

// The name the handler script is loaded under. It shows in stack traces.
const SCRIPT_MODULE_NAME: &str = "/handler.js";

// Heap the snapshot reserves for handlers. Memory may not grow after the
// host instantiates the runtime, so this is all the memory a handler gets.
const HEAP_HEADROOM_BYTES: usize = 8 * 1024 * 1024;

const PRELUDE: &str = include_str!("prelude.js");
const BUFFER: &str = include_str!("../build/buffer.js");
const BUFFER_MODULE: &str = "export const Buffer = globalThis.Buffer; export default { Buffer };";

struct State {
    // The context's runtime. Never used directly, but must outlive it.
    _runtime: Runtime,
    context: Context,
    handle: Option<Persistent<Function<'static>>>,
}

thread_local! {
    static STATE: RefCell<Option<State>> = const { RefCell::new(None) };
}

fn with_state<R>(f: impl FnOnce(&mut State) -> R) -> R {
    STATE.with(|state| f(state.borrow_mut().as_mut().expect("wizer-initialize was not called")))
}

struct WebhookRuntime;

// rquickjs's clock for wasm32-unknown-unknown, which it expects the host to
// provide as an import. Defined here, it reads the types interface instead.
#[unsafe(no_mangle)]
pub extern "C" fn __rquickjs_host_now_us() -> f64 {
    types::unix_time_micros() as f64
}

impl bindings::Guest for WebhookRuntime {
    // Starts QuickJS and installs the globals, then allocates and frees the
    // heap headroom so malloc owns that free space in the snapshot.
    fn wizer_initialize() {
        std::panic::set_hook(Box::new(|info| {
            types::log(types::LogStream::Stderr, &format!("{info}\n"));
        }));

        let runtime = Runtime::new().expect("create quickjs runtime");
        runtime.set_max_stack_size(MAX_STACK_BYTES);
        runtime.set_loader(
            BuiltinResolver::default().with_module("buffer").with_module("node:buffer"),
            BuiltinLoader::default()
                .with_module("buffer", BUFFER_MODULE)
                .with_module("node:buffer", BUFFER_MODULE),
        );
        let context = Context::full(&runtime).expect("create quickjs context");
        context.with(|ctx| {
            install_globals(&ctx)
                .catch(&ctx)
                .unwrap_or_else(|err| panic!("install globals: {}", describe_error(err)));
        });
        runtime.run_gc();
        STATE.with(|state| {
            *state.borrow_mut() = Some(State { _runtime: runtime, context, handle: None });
        });

        let headroom: Vec<u8> = Vec::with_capacity(HEAP_HEADROOM_BYTES);
        std::hint::black_box(&headroom);
    }
}

fn install_globals(ctx: &Ctx<'_>) -> rquickjs::Result<()> {
    let prelude: Function = ctx.eval(PRELUDE)?;
    prelude.call::<_, ()>((natives::object(ctx)?,))?;
    Module::evaluate(ctx.clone(), "buffer", BUFFER)?.finish::<()>()?;
    Ok(())
}

impl script::Guest for WebhookRuntime {
    fn load_script(source: String) -> Result<(), String> {
        with_state(|state| {
            let handle = state.context.with(|ctx| {
                load_script(&ctx, source)
                    .catch(&ctx)
                    .map(|handle| Persistent::save(&ctx, handle))
                    .map_err(describe_error)
            })?;
            state.handle = Some(handle);
            Ok(())
        })
    }

    // Declaring a module compiles it and resolves its imports, but runs none
    // of it. The declared module stays in the context until the host resets
    // the instance's memory.
    fn check_script(source: String) -> Result<(), String> {
        with_state(|state| {
            state.context.with(|ctx| {
                Module::declare(ctx.clone(), SCRIPT_MODULE_NAME, source)
                    .map(|_| ())
                    .catch(&ctx)
                    .map_err(describe_error)
            })
        })
    }
}

// load_script evaluates the script as a module and returns its handle
// function: the handle export, or the default export's handle, or the
// default export itself.
fn load_script<'js>(ctx: &Ctx<'js>, source: String) -> rquickjs::Result<Function<'js>> {
    let (module, evaluated) = Module::declare(ctx.clone(), SCRIPT_MODULE_NAME, source)?.eval()?;
    evaluated.finish::<()>()?;
    let exports = module.namespace()?;
    let mut handle: Value = exports.get("handle")?;
    if handle.is_undefined() {
        let default: Value = exports.get("default")?;
        handle = default
            .as_object()
            .and_then(|object| object.get::<_, Value>("handle").ok())
            .filter(|value| !value.is_undefined())
            .unwrap_or(default);
    }
    handle
        .into_function()
        .ok_or_else(|| Exception::throw_message(ctx, "handler script must export a handle function"))
}

impl handler::Guest for WebhookRuntime {
    fn handle(req: types::Request, config: types::Config) -> Result<(), handler::HandleError> {
        let request = Rc::new(RefCell::new(Some(req)));
        let config = Rc::new(RefCell::new(Some(config)));
        let result = with_state(|state| {
            let handle = state.handle.clone().expect("load-script was not called");
            state.context.with(|ctx| {
                call_handle(&ctx, handle, request.clone(), config.clone())
                    .catch(&ctx)
                    .unwrap_or_else(|err| Err(handler::HandleError::Failed(describe_error(err))))
            })
        });
        // Drop the request and config handles now. The JS objects that
        // pointed at them only see None from here on.
        request.borrow_mut().take();
        config.borrow_mut().take();
        result
    }
}

// call_handle calls the script's handle function and waits for the promise
// it returns, if any. Nothing or null accepts the request; an object with a
// numeric status rejects it.
fn call_handle<'js>(
    ctx: &Ctx<'js>,
    handle: Persistent<Function<'static>>,
    request: Rc<RefCell<Option<types::Request>>>,
    config: Rc<RefCell<Option<types::Config>>>,
) -> rquickjs::Result<Result<(), handler::HandleError>> {
    let handle = handle.restore(ctx)?;
    let request = Class::instance(ctx.clone(), request::JsRequest::new(request))?;
    let secrets = Class::instance(ctx.clone(), request::JsSecrets::new(config.clone()))?;
    let config = Class::instance(ctx.clone(), request::JsConfig::new(config))?;
    let mut result: Value = handle.call((request, config, secrets))?;
    if let Some(promise) = result.as_promise() {
        result = match promise.finish::<Value>() {
            Err(rquickjs::Error::WouldBlock) => {
                return Ok(Err(handler::HandleError::Failed(
                    "handle returned a promise that never settled".to_string(),
                )));
            }
            other => other?,
        };
    }
    if result.is_undefined() || result.is_null() {
        return Ok(Ok(()));
    }
    let rejection = result.as_object().and_then(|object| {
        let status = object.get::<_, Value>("status").ok()?.as_number()?;
        let message: Value = object.get("message").ok()?;
        let message = if message.is_undefined() || message.is_null() {
            String::new()
        } else {
            message.get::<Coerced<String>>().ok()?.0
        };
        Some(handler::Rejection { status: status as u16, message })
    });
    match rejection {
        Some(rejection) => Ok(Err(handler::HandleError::Rejected(rejection))),
        None => Err(Exception::throw_type(ctx, "handle must return nothing or { status, message }")),
    }
}

// describe_error returns a thrown value as a string, followed by its stack
// when it has one.
fn describe_error(err: CaughtError<'_>) -> String {
    let value: Value = match err {
        CaughtError::Error(err) => return err.to_string(),
        CaughtError::Exception(exception) => exception.into_object().into_value(),
        CaughtError::Value(value) => value,
    };
    let text = value
        .get::<Coerced<String>>()
        .map(|text| text.0)
        .unwrap_or_else(|_| "unknown error".to_string());
    match value
        .as_object()
        .and_then(|object| object.get::<_, String>("stack").ok())
        .filter(|stack| !stack.is_empty())
    {
        Some(stack) if stack.starts_with(&text) => stack,
        Some(stack) => format!("{text}\n{}", stack.trim_end()),
        None => text,
    }
}

bindings::export!(WebhookRuntime with_types_in bindings);

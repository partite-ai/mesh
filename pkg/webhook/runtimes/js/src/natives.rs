// The Rust functions prelude.js builds the globals on. They are passed to
// the prelude in one object and are not reachable from scripts.

use base64::Engine as _;
use rquickjs::{Array, ArrayBuffer, Ctx, Exception, Function, Object, TypedArray, Value};
use url::Url;

use crate::bindings::partite::webhook::types;

pub fn object<'js>(ctx: &Ctx<'js>) -> rquickjs::Result<Object<'js>> {
    let natives = Object::new(ctx.clone())?;
    natives.set("log", Function::new(ctx.clone(), log)?)?;
    natives.set("utf8Encode", Function::new(ctx.clone(), utf8_encode)?)?;
    natives.set("utf8Decode", Function::new(ctx.clone(), utf8_decode)?)?;
    natives.set("atob", Function::new(ctx.clone(), atob)?)?;
    natives.set("btoa", Function::new(ctx.clone(), btoa)?)?;
    natives.set("randomBytes", Function::new(ctx.clone(), random_bytes)?)?;
    natives.set("randomFloat", Function::new(ctx.clone(), random_float)?)?;
    natives.set("urlParse", Function::new(ctx.clone(), url_parse)?)?;
    natives.set("urlSet", Function::new(ctx.clone(), url_set)?)?;
    natives.set("formParse", Function::new(ctx.clone(), form_parse)?)?;
    natives.set("formSerialize", Function::new(ctx.clone(), form_serialize)?)?;
    Ok(natives)
}

fn log(to_stderr: bool, message: String) {
    let destination = if to_stderr { types::LogStream::Stderr } else { types::LogStream::Stdout };
    types::log(destination, &message);
}

fn utf8_encode(ctx: Ctx<'_>, text: String) -> rquickjs::Result<TypedArray<'_, u8>> {
    TypedArray::new(ctx, text.into_bytes())
}

fn utf8_decode<'js>(ctx: Ctx<'js>, input: Value<'js>) -> rquickjs::Result<String> {
    let bytes = bytes_from_js(&ctx, &input)?;
    Ok(String::from_utf8_lossy(&bytes).into_owned())
}

// btoa encodes a string of Latin-1 characters, one byte each, as base64.
fn btoa(ctx: Ctx<'_>, text: String) -> rquickjs::Result<String> {
    let mut bytes = Vec::with_capacity(text.len());
    for c in text.chars() {
        let Ok(byte) = u8::try_from(u32::from(c)) else {
            return Err(Exception::throw_message(&ctx, "btoa: the string contains characters outside of Latin1"));
        };
        bytes.push(byte);
    }
    Ok(base64::engine::general_purpose::STANDARD.encode(bytes))
}

// atob decodes base64 into a string with one Latin-1 character per byte.
fn atob(ctx: Ctx<'_>, text: String) -> rquickjs::Result<String> {
    let cleaned: String = text.chars().filter(|c| !c.is_ascii_whitespace()).collect();
    let bytes = base64::engine::general_purpose::STANDARD_NO_PAD
        .decode(cleaned.trim_end_matches('='))
        .map_err(|_| Exception::throw_message(&ctx, "atob: the string is not valid base64"))?;
    Ok(bytes.into_iter().map(char::from).collect())
}

// fill_random fills buffer from the host's random-bytes, which returns at
// most 65536 bytes per call.
fn fill_random(buffer: &mut [u8]) {
    for chunk in buffer.chunks_mut(65536) {
        chunk.copy_from_slice(&types::random_bytes(chunk.len() as u32));
    }
}

fn random_bytes(ctx: Ctx<'_>, length: usize) -> rquickjs::Result<TypedArray<'_, u8>> {
    let mut bytes = vec![0; length];
    fill_random(&mut bytes);
    TypedArray::new(ctx, bytes)
}

// random_float returns a uniform number in [0, 1) from 53 random bits.
fn random_float() -> f64 {
    let mut bytes = [0; 8];
    fill_random(&mut bytes);
    (u64::from_le_bytes(bytes) >> 11) as f64 / (1u64 << 53) as f64
}

// url_parse parses input against base and returns its parts, or throws a
// TypeError.
fn url_parse<'js>(ctx: Ctx<'js>, input: String, base: Option<String>) -> rquickjs::Result<Object<'js>> {
    let parsed = match base {
        Some(base) => Url::parse(&base).and_then(|base| base.join(&input)),
        None => Url::parse(&input),
    };
    match parsed {
        Ok(url) => url_parts(&ctx, &url),
        Err(_) => Err(Exception::throw_type(&ctx, &format!("Invalid URL: {input}"))),
    }
}

// url_set applies one URL setter, such as "pathname", to href and returns
// the new parts. Values the setter rejects leave the URL unchanged, as in
// the URL standard.
fn url_set<'js>(ctx: Ctx<'js>, href: String, part: String, value: String) -> rquickjs::Result<Object<'js>> {
    let mut url = Url::parse(&href).map_err(|_| Exception::throw_type(&ctx, &format!("Invalid URL: {href}")))?;
    use url::quirks;
    match part.as_str() {
        "href" => {
            quirks::set_href(&mut url, &value).map_err(|_| Exception::throw_type(&ctx, &format!("Invalid URL: {value}")))?
        }
        "protocol" => drop(quirks::set_protocol(&mut url, &value)),
        "username" => drop(quirks::set_username(&mut url, &value)),
        "password" => drop(quirks::set_password(&mut url, &value)),
        "host" => drop(quirks::set_host(&mut url, &value)),
        "hostname" => drop(quirks::set_hostname(&mut url, &value)),
        "port" => drop(quirks::set_port(&mut url, &value)),
        "pathname" => quirks::set_pathname(&mut url, &value),
        "search" => quirks::set_search(&mut url, &value),
        "hash" => quirks::set_hash(&mut url, &value),
        _ => return Err(Exception::throw_type(&ctx, &format!("unknown URL part {part}"))),
    }
    url_parts(&ctx, &url)
}

fn url_parts<'js>(ctx: &Ctx<'js>, url: &Url) -> rquickjs::Result<Object<'js>> {
    use url::quirks;
    let parts = Object::new(ctx.clone())?;
    parts.set("href", quirks::href(url))?;
    parts.set("origin", quirks::origin(url))?;
    parts.set("protocol", quirks::protocol(url))?;
    parts.set("username", quirks::username(url))?;
    parts.set("password", quirks::password(url))?;
    parts.set("host", quirks::host(url))?;
    parts.set("hostname", quirks::hostname(url))?;
    parts.set("port", quirks::port(url))?;
    parts.set("pathname", quirks::pathname(url))?;
    parts.set("search", quirks::search(url))?;
    parts.set("hash", quirks::hash(url))?;
    Ok(parts)
}

// form_parse parses application/x-www-form-urlencoded text into
// [[name, value], ...].
fn form_parse(ctx: Ctx<'_>, text: String) -> rquickjs::Result<Array<'_>> {
    let pairs = Array::new(ctx.clone())?;
    for (i, (name, value)) in url::form_urlencoded::parse(text.as_bytes()).enumerate() {
        let pair = Array::new(ctx.clone())?;
        pair.set(0, name.into_owned())?;
        pair.set(1, value.into_owned())?;
        pairs.set(i, pair)?;
    }
    Ok(pairs)
}

fn form_serialize(pairs: Vec<Vec<String>>) -> String {
    let mut serializer = url::form_urlencoded::Serializer::new(String::new());
    for pair in &pairs {
        if let [name, value] = pair.as_slice() {
            serializer.append_pair(name, value);
        }
    }
    serializer.finish()
}

// bytes_from_js reads a Uint8Array (including a Buffer), an ArrayBuffer, or
// another typed array or DataView as bytes. undefined reads as no bytes.
// Each as_bytes slice is copied before any JavaScript runs, which is what
// makes reading it safe.
pub fn bytes_from_js<'js>(ctx: &Ctx<'js>, value: &Value<'js>) -> rquickjs::Result<Vec<u8>> {
    if value.is_undefined() {
        return Ok(Vec::new());
    }
    if let Ok(array) = TypedArray::<u8>::from_value(value.clone()) {
        if let Some(bytes) = unsafe { array.as_bytes() } {
            return Ok(bytes.to_vec());
        }
    }
    if let Some(object) = value.as_object() {
        if let Some(buffer) = ArrayBuffer::from_object(object.clone()) {
            if let Some(bytes) = unsafe { buffer.as_bytes() } {
                return Ok(bytes.to_vec());
            }
        }
        if let Ok(buffer) = object.get::<_, Object>("buffer") {
            let offset: usize = object.get("byteOffset").unwrap_or(0);
            let length: usize = object.get("byteLength").unwrap_or(0);
            if let Some(bytes) = ArrayBuffer::from_object(buffer).and_then(|buffer| unsafe { buffer.as_bytes() }.map(<[u8]>::to_vec)) {
                if offset + length <= bytes.len() {
                    return Ok(bytes[offset..offset + length].to_vec());
                }
            }
        }
    }
    Err(Exception::throw_type(ctx, "expected a Uint8Array or ArrayBuffer"))
}

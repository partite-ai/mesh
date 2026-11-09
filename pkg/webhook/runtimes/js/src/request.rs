// The request, config and secrets objects a handler gets. Each wraps a host
// resource handle, which handle drops when the script's handle function
// returns. Secrets are read through the config resource, but a script gets
// them as an object of their own.

use std::cell::RefCell;
use std::rc::Rc;

use rquickjs::class::Trace;
use rquickjs::{Array, Ctx, Exception, JsLifetime, Object, TypedArray, Value};

use crate::bindings::partite::webhook::types;
use crate::natives::bytes_from_js;

#[derive(Trace, JsLifetime)]
#[rquickjs::class(rename = "Request")]
pub struct JsRequest {
    #[qjs(skip_trace)]
    request: Rc<RefCell<Option<types::Request>>>,
}

impl JsRequest {
    pub fn new(request: Rc<RefCell<Option<types::Request>>>) -> Self {
        Self { request }
    }

    fn with<R>(&self, ctx: &Ctx<'_>, f: impl FnOnce(&types::Request) -> R) -> rquickjs::Result<R> {
        match self.request.borrow().as_ref() {
            Some(request) => Ok(f(request)),
            None => Err(Exception::throw_message(ctx, "request used after handle returned")),
        }
    }
}

#[rquickjs::methods]
impl JsRequest {
    pub fn method(&self, ctx: Ctx<'_>) -> rquickjs::Result<String> {
        self.with(&ctx, |r| r.method())
    }

    pub fn url(&self, ctx: Ctx<'_>) -> rquickjs::Result<String> {
        self.with(&ctx, |r| r.url())
    }

    pub fn header(&self, ctx: Ctx<'_>, name: String) -> rquickjs::Result<Option<String>> {
        self.with(&ctx, |r| r.header(&name))
    }

    pub fn headers<'js>(&self, ctx: Ctx<'js>) -> rquickjs::Result<Array<'js>> {
        let headers = self.with(&ctx, |r| r.headers())?;
        let array = Array::new(ctx.clone())?;
        for (i, (name, value)) in headers.into_iter().enumerate() {
            let pair = Array::new(ctx.clone())?;
            pair.set(0, name)?;
            pair.set(1, value)?;
            array.set(i, pair)?;
        }
        Ok(array)
    }

    pub fn body<'js>(&self, ctx: Ctx<'js>) -> rquickjs::Result<TypedArray<'js, u8>> {
        let body = self.with(&ctx, |r| r.body())?;
        TypedArray::new(ctx, body)
    }

    // setBody takes bytes, or a string, which is sent as UTF-8.
    #[qjs(rename = "setBody")]
    pub fn set_body<'js>(&self, ctx: Ctx<'js>, body: Value<'js>) -> rquickjs::Result<()> {
        let bytes = match body.as_string() {
            Some(text) => text.to_string()?.into_bytes(),
            None => bytes_from_js(&ctx, &body)?,
        };
        self.with(&ctx, |r| r.set_body(&bytes))
    }

    #[qjs(rename = "verifyHmac")]
    pub fn verify_hmac<'js>(
        &self,
        ctx: Ctx<'js>,
        algorithm: String,
        key: Value<'js>,
        signed_data: Array<'js>,
        expected: Value<'js>,
    ) -> rquickjs::Result<bool> {
        let algorithm = match algorithm.as_str() {
            "sha1" => types::HmacAlgorithm::Sha1,
            "sha256" => types::HmacAlgorithm::Sha256,
            "sha512" => types::HmacAlgorithm::Sha512,
            _ => return Err(Exception::throw_type(&ctx, &format!("unknown hmac algorithm {algorithm}"))),
        };
        let key = bytes_from_js(&ctx, &key)?;
        let segments = signed_segments(&ctx, &signed_data)?;
        let expected = bytes_from_js(&ctx, &expected)?;
        self.with(&ctx, |r| r.verify_hmac(algorithm, &key, &segments, &expected))
    }

    #[qjs(rename = "verifySignature")]
    pub fn verify_signature<'js>(
        &self,
        ctx: Ctx<'js>,
        algorithm: String,
        public_key: Value<'js>,
        signed_data: Array<'js>,
        signature: Value<'js>,
    ) -> rquickjs::Result<bool> {
        let algorithm = match algorithm.as_str() {
            "ed25519" => types::SignatureAlgorithm::Ed25519,
            "ecdsa-p256-sha256" => types::SignatureAlgorithm::EcdsaP256Sha256,
            "rsa-pkcs1-sha256" => types::SignatureAlgorithm::RsaPkcs1Sha256,
            "rsa-pss-sha256" => types::SignatureAlgorithm::RsaPssSha256,
            _ => return Err(Exception::throw_type(&ctx, &format!("unknown signature algorithm {algorithm}"))),
        };
        let public_key = bytes_from_js(&ctx, &public_key)?;
        let segments = signed_segments(&ctx, &signed_data)?;
        let signature = bytes_from_js(&ctx, &signature)?;
        self.with(&ctx, |r| r.verify_signature(algorithm, &public_key, &segments, &signature))
    }
}

// signed_segments reads [{ tag: "bytes", val: bytes }, { tag: "body" }, ...].
fn signed_segments<'js>(ctx: &Ctx<'js>, array: &Array<'js>) -> rquickjs::Result<Vec<types::SignedSegment>> {
    let mut segments = Vec::with_capacity(array.len());
    for item in array.iter::<Object>() {
        let item = item?;
        let tag: String = item.get("tag")?;
        segments.push(match tag.as_str() {
            "body" => types::SignedSegment::Body,
            "bytes" => types::SignedSegment::Bytes(bytes_from_js(ctx, &item.get("val")?)?),
            _ => return Err(Exception::throw_type(ctx, &format!("unknown signed segment tag {tag}"))),
        });
    }
    Ok(segments)
}

#[derive(Trace, JsLifetime)]
#[rquickjs::class(rename = "Config")]
pub struct JsConfig {
    #[qjs(skip_trace)]
    config: Rc<RefCell<Option<types::Config>>>,
}

impl JsConfig {
    pub fn new(config: Rc<RefCell<Option<types::Config>>>) -> Self {
        Self { config }
    }
}

#[rquickjs::methods]
impl JsConfig {
    pub fn get(&self, ctx: Ctx<'_>, key: String) -> rquickjs::Result<Option<String>> {
        match self.config.borrow().as_ref() {
            Some(config) => Ok(config.get(&key)),
            None => Err(Exception::throw_message(&ctx, "config used after handle returned")),
        }
    }
}

#[derive(Trace, JsLifetime)]
#[rquickjs::class(rename = "Secrets")]
pub struct JsSecrets {
    #[qjs(skip_trace)]
    config: Rc<RefCell<Option<types::Config>>>,
}

impl JsSecrets {
    pub fn new(config: Rc<RefCell<Option<types::Config>>>) -> Self {
        Self { config }
    }
}

#[rquickjs::methods]
impl JsSecrets {
    pub fn get(&self, ctx: Ctx<'_>, name: String) -> rquickjs::Result<Option<String>> {
        match self.config.borrow().as_ref() {
            Some(config) => Ok(config.secret(&name)),
            None => Err(Exception::throw_message(&ctx, "secrets used after handle returned")),
        }
    }
}

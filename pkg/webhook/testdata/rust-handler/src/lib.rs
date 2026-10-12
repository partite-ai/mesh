// A webhook handler written directly against the webhook-handler world.
// It rejects requests without an X-Token header that matches the token
// config value, and wraps the body in {"payload": ...}.

wit_bindgen::generate!({
    path: "../../wit/webhook.wit",
    world: "webhook-handler",
});

use exports::partite::webhook::handler::{Guest, HandleError, Rejection};
use partite::webhook::types::{Config, Request};

struct Handler;

impl Guest for Handler {
    fn handle(req: Request, config: Config) -> Result<(), HandleError> {
        if req.header("X-Token") != config.get("token") {
            return Err(HandleError::Rejected(Rejection { status: 403, message: "bad token".to_string() }));
        }
        let mut body = b"{\"payload\":".to_vec();
        body.extend(req.body());
        body.push(b'}');
        req.set_body(&body);
        Ok(())
    }
}

export!(Handler);

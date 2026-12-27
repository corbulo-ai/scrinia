use axum::{routing::post, Router};

fn sink(s: String) {}

fn other(s: String) {}

async fn create(body: String) {
    sink(body);
}

async fn list(n: u32) {}

pub fn serve() -> Router {
    Router::new()
        .route("/items", post(create))
        .route("/counts", post(list))
}

pub async fn send() {
    let _ = reqwest::Client::new()
        .post("http://localhost/items")
        .body("widget")
        .send()
        .await;
}

pub async fn send_unsent() {
    let b = reqwest::Client::new().post("http://localhost/items").body("kept");
    other(String::new());
    drop(b);
}

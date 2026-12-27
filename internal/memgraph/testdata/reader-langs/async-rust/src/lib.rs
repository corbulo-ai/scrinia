pub async fn fetch_it() -> u32 {
    1
}

// load awaits the future fetch_it's call yields.
pub async fn load() -> u32 {
    fetch_it().await
}

// plain (control): not async; it returns the future without awaiting it.
pub fn plain() -> impl std::future::Future<Output = u32> {
    fetch_it()
}

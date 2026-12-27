use std::future::Future;

pub struct Task<T>(Option<T>);

pub fn spawn<T: Send + 'static>(future: impl Future<Output = T> + Send + 'static) -> Task<T> {
    unimplemented!()
}

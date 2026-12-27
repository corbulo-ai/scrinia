use std::future::Future;

pub struct JoinHandle<T>(Option<T>);

pub fn spawn<F>(f: F) -> JoinHandle<F::Output>
where
    F: Future + 'static,
{
    unimplemented!()
}

use std::future::Future;

pub fn spawn_local<F>(future: F)
where
    F: Future + 'static,
{
    unimplemented!()
}

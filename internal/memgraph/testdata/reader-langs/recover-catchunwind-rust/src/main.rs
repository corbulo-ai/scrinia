use std::panic;

fn boom(x: i64) {
    if x < 0 {
        panic!("negative");
    }
}

// inner: the panic in the closure stops at catch_unwind's call.
fn inner(x: i64) -> bool {
    panic::catch_unwind(|| {
        boom(x);
    })
    .is_ok()
}

// deeper: the closure calls a function that panics; the panic still stops at the call.
fn helper(x: i64) {
    boom(x);
}

fn deeper(x: i64) -> bool {
    panic::catch_unwind(|| helper(x)).is_ok()
}

// after: the panic after catch_unwind returns is outside it.
fn after(x: i64) {
    let _ = panic::catch_unwind(|| ());
    boom(x);
}

// twice: the closure runs under catch_unwind and is called directly too, under nothing.
fn twice() {
    let f = || boom(-1);
    let _ = panic::catch_unwind(f);
    f();
}

// spawned: the closure catch_unwind runs spawns a thread whose closure panics there, outside catch_unwind's call.
fn spawned() {
    let _ = panic::catch_unwind(|| {
        std::thread::spawn(|| boom(-1));
    });
}

fn main() {
    inner(-1);
    deeper(-1);
    after(-1);
    twice();
    spawned();
}

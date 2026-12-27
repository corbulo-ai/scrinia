// Stored-flow holes for the behaviour-model slice S1b, read with Function.flow; not fixed by S1.
// pick: `match` is a chain of tests with no Switch region.
// (Gate::fill in lib.rs: the guard's drop at the normal exit is inside the guard's own finaliser region, so a drop
// that panics runs the drop again at the catcher.)
use std::sync::Mutex;

pub fn pick(v: i32) -> &'static str {
    match v {
        1 => "one",
        2 | 3 => "few",
        _ => "many",
    }
}

pub fn bump(m: &Mutex<i64>, fail: bool) {
    let mut g = m.lock().unwrap();
    if fail {
        return;
    }
    *g += 1;
}

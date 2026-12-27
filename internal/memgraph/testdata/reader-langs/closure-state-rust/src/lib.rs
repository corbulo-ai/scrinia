//! Reads a member of a struct inside a closure that borrowed it or took it by move.

#[derive(Clone, Copy)]
pub struct Seat {
    pub role: &'static str,
    pub note: &'static str,
}

fn reserve<F: Fn() -> &'static str>(invite: F) -> &'static str {
    invite()
}

fn borrowed_role(s: &Seat) -> &'static str {
    s.role
}

pub fn borrowed() -> &'static str {
    let mut s = Seat { role: "before", note: "n" };
    s.role = "borrowed";
    let f = || borrowed_role(&s);
    let r = f();
    s.role = "after";
    r
}

fn moved_role(s: &Seat) -> &'static str {
    s.role
}

// The closure takes a copy: what is written to s after its creation is not what it reads.
pub fn moved() -> &'static str {
    let mut s = Seat { role: "moved", note: "n" };
    let f = move || moved_role(&s);
    s.role = "left";
    let r = f();
    if s.role == "left" {
        return r;
    }
    s.note
}

fn handed_role(s: &Seat) -> &'static str {
    s.role
}

pub fn handed() -> &'static str {
    let mut s = Seat { role: "handed", note: "n" };
    let r = reserve(|| handed_role(&s));
    s.role = "later";
    if s.role == "later" {
        return r;
    }
    s.note
}

fn returned_role(s: &Seat) -> &'static str {
    s.role
}

pub fn returned() -> impl Fn() -> &'static str {
    let s = Seat { role: "made", note: "n" };
    move || returned_role(&s)
}

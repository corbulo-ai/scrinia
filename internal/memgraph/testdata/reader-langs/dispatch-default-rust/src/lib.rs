trait Shape {
    fn area(&self) -> i64 {
        0
    }
}

struct Sq {
    s: i64,
}

impl Shape for Sq {
    fn area(&self) -> i64 {
        self.s * self.s
    }
}

struct Dot;

impl Shape for Dot {}

fn total(s: &dyn Shape) -> i64 {
    s.area()
}

pub fn run() -> i64 {
    total(&Sq { s: 2 }) + total(&Dot)
}

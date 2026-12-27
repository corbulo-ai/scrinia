/// counter returns a closure that owns its copy of start, and one that borrows step.
pub fn counter(start: i32, step: i32) -> i32 {
    let base = start;
    let owned = move || base + 1;
    let borrowed = || step * 2;
    owned() + borrowed()
}

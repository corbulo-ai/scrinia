pub struct Gate {
    pub open: bool,
    pub max: i64,
    pub slots: i64,
}

pub struct Guard;

impl Drop for Guard {
    fn drop(&mut self) {}
}

impl Gate {
    pub fn fill(&mut self, xs: &[i64]) -> i64 {
        if !self.open {
            return 0;
        }
        let _g = Guard;
        let mut n = 0;
        for x in xs {
            if *x < 0 {
                panic!("negative");
            }
            n += *x;
        }
        if n > self.max {
            self.slots = self.max;
        } else {
            self.slots = n;
        }
        n
    }
}

pub mod s1b;

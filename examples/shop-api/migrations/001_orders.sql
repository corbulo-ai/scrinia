CREATE TABLE orders (
    id     text PRIMARY KEY,
    status text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'paid', 'cancelled'))
);

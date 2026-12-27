package app;

/** A package-private interface: only classes of package app implement it. */
final class Shapes {
    private Shapes() {
    }

    interface Shape {
        int area();
    }

    static final class Square implements Shape {
        @Override
        public int area() {
            return 4;
        }
    }

    static int total(Shape s) {
        return s.area();
    }
}

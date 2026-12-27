package app;

/** A third implementation of Shapes.Shape, in a file javac's parser rejects. */
final class Tri implements Shapes.Shape {
    @Override
    public int area() {
        return 3;
    }
}

@@ (

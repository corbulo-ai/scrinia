package cs;

import java.util.function.Supplier;

/** Reads a member of an object inside a lambda that captured the reference to it (an effectively final local). */
class App {
  static class Seat {
    String role;
    String note;

    Seat(String role, String note) {
      this.role = role;
      this.note = note;
    }
  }

  static String reserve(Supplier<String> invite) {
    return invite.get();
  }

  static String calledRole(Seat s) {
    return s.role;
  }

  static String called() {
    Seat s = new Seat("called", "n");
    Supplier<String> f = () -> calledRole(s);
    return f.get();
  }

  static String changedRole(Seat s) {
    return s.role;
  }

  static String changed() {
    Seat s = new Seat("before", "n");
    Supplier<String> f = () -> changedRole(s);
    s.role = "between";
    String r = f.get();
    s.role = "after";
    return r;
  }

  static String handedRole(Seat s) {
    return s.role;
  }

  static String handed() {
    Seat s = new Seat("handed", "n");
    String r = reserve(() -> handedRole(s));
    s.role = "later";
    return r;
  }

  static String returnedRole(Seat s) {
    return s.role;
  }

  static Supplier<String> returned() {
    Seat s = new Seat("made", "n");
    Supplier<String> f = () -> returnedRole(s);
    s.role = "left";
    return f;
  }
}

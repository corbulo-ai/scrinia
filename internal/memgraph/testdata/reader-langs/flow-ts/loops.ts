export class Counter {
  count = 0;
  inner = 0;

  tally(n: number): void {
    for (let i = 0; i < n; i++) {
      this.count = i;
    }
  }

  nested(n: number, m: number): void {
    for (let i = 0; i < n; i++) {
      for (let j = 0; j < m; j++) {
        this.inner = j;
      }
    }
    this.count = n;
  }
}

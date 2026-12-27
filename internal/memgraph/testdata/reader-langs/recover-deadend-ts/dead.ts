// neverCalled: no code calls it and it is no entry of the program.
function neverCalled(): void {
  throw new Error("dead");
}

// keep: the arrow function it makes is never called.
function keep(): void {
  const f = (): void => {
    throw new Error("kept");
  };
  void f;
}

function main(): void {
  keep();
}

main();

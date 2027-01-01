------------------------------- MODULE locks -------------------------------
(* Can actors that take locks come to wait for each other in a circle? This module is the same for every program: what is of  *)
(* one is in the module program: Code, the steps of its functions, and Case, what is asked of them. A behaviour is one of one case. *)
(* Fewer states are looked at than there are, in four ways, each with its reason below: at OBJECTS, Free, Alone and All. What would  *)
(* go wrong without the reason is a case of cmd/regulus/locks_smaller_test.go.                                                     *)
EXTENDS Naturals, Sequences, FiniteSets, TLC, program
VARIABLES
  case,   \* the number of the case
  stack,  \* actor -> the functions it is in, each [f, n: the step it is at, at: name -> object]
  held,   \* actor -> the locks it holds, in the order it took them, each [lock, of: an object, read, at: where it took it]
  link,   \* <<object, field>> -> the object the field leads to, of those that somebody has looked at
  said    \* for the reader of a way: the case, who has just moved (0: nobody), where each actor is, who waits for whom, and
          \* where each took what it holds

(* A case is a record:
     known    TRUE: one actor begins one of `begins`, once; others run what is started, or one of `repeats`. Two objects are one
              only if their names say so, else a lock of one is not taken while that of the other is held, and where it is not
              clear what is given back the actor stands still. What happens here happens in the program if control takes the
              ways it takes here: what a test comes to is not known here, but for the tests that the steps have worked in.
              FALSE: every actor begins any of `begins`, on any object, again and again. An object that is not known may be any,
              and what may be given back may stay. What happens in the program, with so many actors and objects, happens here.
     shares   of a known case: one of `repeats` may run on an object that is in use
     again    the locks that their holder may take again
     yields   those of which a reader waits behind a writer that waits
     leaves   an actor begins again only where it holds nothing
     doubts   of a known case: it is told where it has made a difference whether two objects are one
     actors, objects   how many there are
     asks     what is asked: <<0, a lock>>, for a circle through it; <<a function, a step of it>>, whether one may come to wait there
              for ever, in a circle or for one that does
     most     how many states are looked at
   A step is a record with do, to (the steps that may follow), alone (TRUE: see Next), names (those that this step or a
   later one uses), and for
     take     lock, of, read, tries (it does not wait: where it cannot take the lock it goes on to a step of else)
     give     lock (0: any), of, sure (FALSE: which it gives back is not known)
     call     runs: the functions of which one runs, each [f, gives: a name in it -> what that is here] (f = 0: it takes no lock),
              raise: what may follow if that raises
     start    runs: the functions of which one runs beside
     compute  name: it stands for another object from here on
     pass
     end      raises
   A name (of) is a sequence: what the function knows an object by, then the fields that lead from there to the one meant. *)
C       == Case[case]
Actor   == 1..C.actors
Idle(a) == stack[a] = <<>>
Top(a)  == stack[a][Len(stack[a])]
Now(a)  == Code[Top(a).f][Top(a).n]

(* OBJECTS. In a known case one is a sequence: a number that no other begins with, and the fields that led to it. A lock that lies
   in an object, and not behind a pointer, may be named by that object: no two objects have it in common, so two takes are of one
   lock under the one name just when they are under the other, and the same actors wait for each other. *)
One == IF C.known THEN <<0>> ELSE 0
Mine(a) == {held[a][i] : i \in DOMAIN held[a]}
InHand == UNION {{l.of : l \in Mine(a)} \cup UNION {{stack[a][i].at[x] : x \in DOMAIN stack[a][i].at} : i \in DOMAIN stack[a]} : a \in Actor}
Used  == {o[1] : o \in InHand}                                                  \* of a known case
Taken == InHand \cup {d[1] : d \in DOMAIN link} \cup {link[d] : d \in DOMAIN link}  \* of another
Unknown ==
  IF C.known THEN {<<CHOOSE n \in 1..(Cardinality(Used) + 1) : n \notin Used>>}
  ELSE LET others == (1..C.objects) \ Taken IN
       (Taken \ {0}) \cup (IF others = {} THEN {} ELSE {CHOOSE n \in others : \A m \in others : n <= m})  \* a new one is as good as another

RECURSIVE Follow(_, _)
Follow(o, fields) ==
  IF fields = <<>> THEN o
  ELSE Follow(IF C.known THEN Append(o, Head(fields)) ELSE link[<<o, Head(fields)>>], Tail(fields))
Object(a, name) == Follow(IF Head(name) = "one" THEN One ELSE Top(a).at[Head(name)], Tail(name))

RECURSIVE Unseen(_, _)
Unseen(o, fields) ==  \* the first field on the way that nobody has looked at
  IF C.known \/ fields = <<>> THEN {}
  ELSE IF <<o, Head(fields)>> \in DOMAIN link THEN Unseen(link[<<o, Head(fields)>>], Tail(fields))
  ELSE {<<o, Head(fields)>>}

Names(a) ==
  IF Idle(a) THEN {}
  ELSE CASE Now(a).do = "take"                          -> {Now(a).of}
         [] Now(a).do = "give" /\ Now(a).sure           -> {Now(a).of}
         [] Now(a).do \in {"call", "start"}             -> UNION {{r.gives[x] : x \in DOMAIN r.gives} : r \in {y \in Now(a).runs : y.f # 0}}
         [] OTHER                                       -> {}
NewNames(a) == {Head(n) : n \in Names(a)} \ (IF Idle(a) THEN {} ELSE {"one"} \cup DOMAIN Top(a).at)
NewLinks(a) == IF NewNames(a) # {} THEN {} ELSE UNION {Unseen(Object(a, <<Head(n)>>), Tail(n)) : n \in Names(a)}
Looks(a)    == NewNames(a) # {} \/ NewLinks(a) # {}

(* WAITING *)
Holds(a, l, o)  == \E h \in Mine(a) : h.lock = l /\ h.of = o
Writes(a, l, o) == \E h \in Mine(a) : h.lock = l /\ h.of = o /\ ~h.read
Takes(a) == ~Idle(a) /\ ~Looks(a) /\ Now(a).do = "take"
Doubt(a) ==  \* somebody holds a lock that may be the one a is at, and may be another
  LET s == Now(a) IN
  C.known /\ \E b \in Actor \ {a} : \E h \in Mine(b) : h.lock = s.lock /\ h.of # Object(a, s.of) /\ ~(h.read /\ s.read)
Holders(a) ==  \* those whose locks do not let a take the one it is at
  LET s == Now(a)  o == Object(a, s.of) IN
  {b \in Actor \ {a} : IF s.read THEN Writes(b, s.lock, o) ELSE Holds(b, s.lock, o)}
  \cup (IF ~Holds(a, s.lock, o) \/ (s.read /\ ~Writes(a, s.lock, o)) \/ (s.lock \in C.again /\ Writes(a, s.lock, o)) THEN {} ELSE {a})
Before(a) ==  \* the writers that wait and that a, a reader, waits behind
  LET s == Now(a)  o == Object(a, s.of) IN
  IF s.lock \notin C.yields \/ ~s.read \/ (s.lock \in C.again /\ Holds(a, s.lock, o)) THEN {}
  ELSE {b \in Actor \ {a} : Takes(b) /\ Now(b).lock = s.lock /\ ~Now(b).read /\ ~Now(b).tries /\ Object(b, Now(b).of) = o /\ Holders(b) # {}}
WaitsFor(a) == IF Takes(a) /\ ~Now(a).tries THEN Holders(a) \cup Before(a) ELSE {}
Said(mover) ==
  <<case, mover, [a \in Actor |-> [i \in DOMAIN stack[a] |-> <<stack[a][i].f, stack[a][i].n>>]],
          [a \in Actor |-> [b \in Actor |-> IF b \in WaitsFor(a) THEN 1 ELSE 0]],
          [a \in Actor |-> [i \in DOMAIN held[a] |-> <<held[a][i].lock, held[a][i].at[1], held[a][i].at[2]>>]]>>
Waits(a) == {b \in Actor : said[4][a][b] = 1}
RECURSIVE Reach(_, _)
Reach(S, n) == IF n = 0 THEN S ELSE Reach(S \cup UNION {Waits(b) : b \in S}, n - 1)
Round == {a \in Actor : a \in Reach(Waits(a), C.actors)}  \* those that wait for each other in a circle
Stuck == {a \in Actor : Reach(Waits(a), C.actors) \cap Round # {}}  \* and those that wait for one of them

(* What is told of a case: through which locks a circle was found, and once that not all of it was looked at. TLC keeps it
   with one worker. *)
Deep == 1  Many == 2  Unsure == 3
Told        == TLCGet(case)
Note(what)  == what \in Told.cut \/ (TLCSet(case, [Told EXCEPT !.cut = @ \cup {what}]) /\ PrintT(<<"not all", case, what>>))
ASSUME \A i \in DOMAIN Case : TLCSet(i, [seen |-> 0, found |-> {}, cut |-> {}])

(* STEPS *)
Free(a) == Idle(a) /\ held[a] = <<>>
(* What a step and all that may follow it do not name is forgotten. No later step can ask what it was, so no step and no wait
   comes out differently. The object is not free for that: its number is in use as long as a lock is held on it, another function
   names it or a field leads to it, so that no new object is taken for it. *)
Frame(f, n, at) == [f |-> f, n |-> n, at |-> [x \in DOMAIN at \cap Code[f][n].names |-> at[x]]]
First(f, o)     == Frame(f, 1, "self" :> o)
Given(a, r)     == Frame(r.f, 1, [x \in DOMAIN r.gives |-> Object(a, r.gives[x])])
Put(a, fr)      == [stack EXCEPT ![a][Len(stack[a])] = fr]
To(a, n)        == Put(a, Frame(Top(a).f, n, Top(a).at))
Look(a) ==
  /\ UNCHANGED <<case, held>>
  /\ IF NewNames(a) # {}
     THEN /\ \E o \in Unknown : stack' = Put(a, [Top(a) EXCEPT !.at = (CHOOSE x \in NewNames(a) : TRUE) :> o @@ @])
          /\ UNCHANGED link
     ELSE /\ \E o \in Unknown : link' = (CHOOSE x \in NewLinks(a) : TRUE) :> o @@ link
          /\ UNCHANGED stack
Other(a) ==  \* somebody holds a lock of another object that may be the one a is at
  C.known /\ C.doubts /\ \E b \in Actor : \E h \in Mine(b) : h.lock = Now(a).lock /\ h.of # Object(a, Now(a).of) /\ ~(h.read /\ Now(a).read)
Take(a) ==
  LET s == Now(a) IN
  /\ Other(a) => Note(Unsure)
  /\ \/ /\ Holders(a) \cup Before(a) = {} /\ ~Doubt(a)
       /\ held' = [held EXCEPT ![a] = Append(@, [lock |-> s.lock, of |-> Object(a, s.of), read |-> s.read, at |-> <<Top(a).f, Top(a).n>>])]
       /\ \E n \in s.to : stack' = To(a, n)
    \/ /\ s.tries /\ UNCHANGED held /\ (C.known => Holders(a) \cup Before(a) # {})
       /\ \E n \in s.else : stack' = To(a, n)
RECURSIVE Without(_, _)
Without(s, gone) ==  \* the sequence without the places gone
  IF s = <<>> THEN <<>>
  ELSE LET n == Len(s)  rest == Without(SubSeq(s, 1, n - 1), gone) IN IF n \in gone THEN rest ELSE Append(rest, s[n])
These(a) == {i \in DOMAIN held[a] : Now(a).lock \in {0, held[a][i].lock}}  \* that a may give back
Its(a)   == IF Now(a).sure THEN {i \in These(a) : held[a][i].of = Object(a, Now(a).of)} ELSE {}
TooDeep(a, r) == r.f # 0 /\ Cardinality({i \in DOMAIN stack[a] : stack[a][i].f = r.f}) > 1
Stands(a) ==  \* a, at a step that is no take, cannot do it
  \/ Now(a).do = "give" /\ C.known /\ Its(a) = {} /\ These(a) # {}
  \/ Now(a).do = "call" /\ \A r \in Now(a).runs : TooDeep(a, r)
Give(a) ==
  LET s == Now(a)
      these == These(a)
      last  == {i \in Its(a) : \A j \in Its(a) : j <= i} IN
  /\ (C.known /\ C.doubts /\ (Stands(a) \/ (~s.sure /\ these # {}))) => Note(Unsure)
  /\ ~Stands(a)
  /\ \E gone \in IF s.sure THEN {last} ELSE {{}} \cup {{i} : i \in these} :
       held' = [held EXCEPT ![a] = Without(held[a], gone)]
  /\ \E n \in s.to : stack' = To(a, n)
Call(a) ==
  /\ UNCHANGED held
  /\ \E r \in Now(a).runs :
       IF r.f = 0 THEN \E n \in Now(a).to \cup Now(a).raise : stack' = To(a, n)
       ELSE IF TooDeep(a, r) THEN Note(Deep) /\ FALSE
       ELSE stack' = [stack EXCEPT ![a] = Append(@, Given(a, r))]
Start(a) ==
  /\ UNCHANGED held
  /\ \E n \in Now(a).to, r \in Now(a).runs :
       IF C.known /\ r.f # 0 /\ \E b \in Actor : Free(b)
       THEN stack' = [To(a, n) EXCEPT ![CHOOSE b \in Actor : Free(b)] = <<Given(a, r)>>]
       ELSE stack' = To(a, n)
Compute(a) ==
  /\ UNCHANGED held
  /\ \E n \in Now(a).to :
       stack' = Put(a, Frame(Top(a).f, n, [x \in DOMAIN Top(a).at \ {Now(a).name} |-> Top(a).at[x]]))
Pass(a) == UNCHANGED held /\ \E n \in Now(a).to : stack' = To(a, n)
End(a) ==
  /\ UNCHANGED held
  /\ LET rest == SubSeq(stack[a], 1, Len(stack[a]) - 1) IN
     IF rest = <<>> THEN stack' = [stack EXCEPT ![a] = <<>>]
     ELSE LET caller == rest[Len(rest)]  call == Code[caller.f][caller.n] IN
          \E n \in IF Now(a).raises THEN call.raise ELSE call.to : stack' = [stack EXCEPT ![a] = [rest EXCEPT ![Len(rest)] = Frame(caller.f, n, caller.at)]]
Begin(a) ==
  /\ Idle(a) /\ UNCHANGED held
  /\ \E f \in IF C.known THEN C.repeats ELSE C.begins, o \in Unknown \cup (IF C.shares THEN InHand ELSE {}) :
       ((C.known \/ C.leaves) => Free(a)) /\ stack' = [stack EXCEPT ![a] = <<First(f, o)>>]
Step(a) ==
  /\ UNCHANGED case
  /\ CASE Idle(a)              -> Begin(a)
       [] Now(a).do = "take"    -> Take(a)
       [] Now(a).do = "give"    -> Give(a)
       [] Now(a).do = "call"    -> Call(a)
       [] Now(a).do = "start"   -> Start(a)
       [] Now(a).do = "compute" -> Compute(a)
       [] Now(a).do = "pass"    -> Pass(a)
       [] Now(a).do = "end"     -> End(a)
  /\ link' = LET near == InHand' \cup {link[d] : d \in {x \in DOMAIN link : x[1] \in InHand'}} IN  \* what is out of sight may be anything
             [d \in {x \in DOMAIN link : x[1] \in near} |-> link[d]]

Init ==
  /\ case \in DOMAIN Case
  /\ link = <<>>
  /\ held = [a \in Actor |-> <<>>]
  /\ IF C.known THEN \E f \in C.begins : stack = [a \in Actor |-> IF a = 1 THEN <<First(f, <<1>>)>> ELSE <<>>]
     ELSE stack = [a \in Actor |-> <<>>]
  /\ said = Said(0)
(* A step that only its actor sees, and one that gives a lock back, may come before those of the others: what these can do, they can
   do after it, and an actor that waits in a circle is not at one, nor is a wait in the circle one for it. So nobody else moves until
   it is done, and no circle is lost by it. Two things would keep the others from moving for ever: control that comes round
   without a take, so one step of each such round is not alone; and a step that cannot be done, so that is not alone either. In a
   known case a try to take a lock may come out another way by it: such a case says what can happen, not that nothing else can. *)
Alone(a) == ~Idle(a) /\ Now(a).alone /\ ~Stands(a)
Next ==
  IF \E a \in Actor : Looks(a) THEN Look(CHOOSE a \in Actor : Looks(a)) /\ said' = Said(0)'
  ELSE IF \E a \in Actor : Alone(a) THEN \E a \in {CHOOSE b \in Actor : Alone(b)} : Step(a) /\ said' = Said(a)'
  ELSE \E a \in Actor : Step(a) /\ said' = Said(a)'
(* Two states are one if only the actors change places: each is taken with what it is in and what it holds together, no step asks
   which number an actor has, and so what follows the one follows the other, with the same circles through the same locks. *)
All  == LET is(a) == <<stack[a], held[a]>> IN <<case, link, [x \in {is(a) : a \in Actor} |-> Cardinality({a \in Actor : is(a) = x})]>>
Spec == Init /\ [][Next]_<<case, stack, held, link, said>>

(* THE ANSWER. For each lock and each step asked for, the first circle is told, with the way to it. *)
NoCircle ==
  LET met == {<<0, Now(a).lock>> : a \in Round} \cup {<<Top(a).f, Top(a).n>> : a \in Stuck}
      new == (met \cap C.asks) \ Told.found IN
  new = {} \/ (TLCSet(case, [Told EXCEPT !.found = @ \cup new]) /\ FALSE)
Within ==
  /\ Told.found # C.asks
  /\ TLCSet(case, [Told EXCEPT !.seen = @ + 1])
  /\ Told.seen <= C.most \/ (Note(Many) /\ FALSE)
==============================================================================

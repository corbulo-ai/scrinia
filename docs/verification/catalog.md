# Catalog of rules

A **rule** is one statement about code that should be true, such as "Nothing is divided by zero." This page lists all 274 rules, one table for each of the 9 **categories** (groups of rules), and one for the 7 rules that have no target.

## How to read the tables

| Column | What it says |
|---|---|
| Number | The number of the rule, with a link to its rule file where it has one |
| Rule | The rule itself |
| Target | The class of things in a program that the rule is about. [Targets](#targets) explains the names |
| Answered by | `solver`: a rule file whose models a solver decides. `graph only`: a rule file that only lists facts from the code graph for a reader. `built into the generator`: no rule file; the model generator adds the rule by itself where it applies |
| Broken locations read in source | What a reader found who ran the rule on real code and read Broken locations in the source |

The last column has these values:

| Value | Meaning |
|---|---|
| no Broken | The run gave no Broken location. It does not say that the rule holds: locations can be Safe if or Not finished |
| Broken: 1 real, 2 false, 1 unclear | Of the Broken locations that were read, how many are a real breach of the rule, how many are not, and how many the reader could not decide |
| no locations | The rule applied nowhere in the code that was tried |
| not read | The rule runs, and nobody has compared its results with source yet |
| (empty) | A graph only rule has no results to read |

Most rules were read on one project. The `# checked:` line of the rule file has the same counts. The readings were done with a table of call roles; rules 9, 16, 24, 28, 40, 61, 62, 63, 65, 67, 74, 82, 88, 94 and 228 need it and [do not run here](running.md#what-needs-the-table-of-call-roles). [results.md](results.md#how-far-to-trust-it-today) says what these outcomes mean for the rules as a whole.

## Counts

| Category | Rules | Solver | Graph only | Built into the generator |
|---|---|---|---|---|
| [Ways in](#ways-in) | 33 | 31 | 2 | 0 |
| [Checks and secrets](#checks-and-secrets) | 21 | 19 | 2 | 0 |
| [State](#state) | 61 | 49 | 11 | 1 |
| [At the same time](#at-the-same-time) | 18 | 13 | 2 | 3 |
| [To and from outside](#to-and-from-outside) | 36 | 30 | 5 | 1 |
| [Side by side, and the end](#side-by-side-and-the-end) | 11 | 9 | 2 | 0 |
| [Contracts](#contracts) | 13 | 8 | 5 | 0 |
| [Settings, programs, delivery](#settings-programs-delivery) | 26 | 9 | 17 | 0 |
| [The rest of the code](#the-rest-of-the-code) | 48 | 35 | 8 | 5 |
| [No target](#no-target) | 7 | 3 | 4 | 0 |
| All | 274 | 206 | 58 | 10 |

## Ways in

| Number | Rule | Target | Answered by | Broken locations read in source |
|---|---|---|---|---|
| [1](../../verification/rules/1.graphql) | Every way to make a change asks for the right to make exactly this change. | `contract-function`, `check` | solver | Broken: 1 false |
| [2](../../verification/rules/2.graphql) | Nobody reaches a protected action without being signed in. | `route` | solver | not read |
| [3](../../verification/rules/3.graphql) | Users reach only what belongs to them (their account, tenant, company or room). | `chain-entry`, `table` | solver | Broken: 2 false |
| [4](../../verification/rules/4.graphql) | Money is taken only from whoever asked for the transfer or agreed to it. | `contract-function` | solver | Broken: 2 false, 1 unclear |
| [5](../../verification/rules/5.graphql) | The initial set-up can run only once, and nobody can run it before the people it is meant for. | `contract-function` | solver | not read |
| [6](../../verification/rules/6.graphql) | A request can set only the fields meant for it, so users cannot raise their own rights. | `route` | solver | no Broken |
| [7](../../verification/rules/7.graphql) | Who somebody is does not rest on what the client merely claims. | `route` | solver | not read |
| [10](../../verification/rules/10.graphql) | A response shows only what the user who asked for it may see. | `route` | solver | no Broken |
| [11](../../verification/rules/11.graphql) | When a check says no, the work is not done. | `route`, `check` | solver | not read |
| [12](../../verification/rules/12.graphql) | Checks run in the right order, before everything they protect. | `route` | solver | no Broken |
| [19](../../verification/rules/19.graphql) | A refused or failed request has changed nothing. | `route` | solver | not read |
| [20](../../verification/rules/20.graphql) | Work done for a user has only that user's rights, also later in the background. | `job` | solver | not read |
| [22](../../verification/rules/22.graphql) | No single role can do both halves of an action that needs two. | `contract-function` | solver | not read |
| [23](../../verification/rules/23.graphql) | Another website cannot make the user's browser act on our site, nor read our answers. | `route` | solver | not read |
| [40](../../verification/rules/40.graphql) | Guessing is slowed down: wherever a secret is tested, the tries per person are limited, counted over all ways in. | `route`, `check` | solver | not read |
| [41](../../verification/rules/41.graphql) | The function that runs is the one that was meant: no route hides another, and an override really overrides. | `route` | graph only |  |
| [43](../../verification/rules/43.graphql) | What is booked is what really moved: value received is measured, then booked or refused. | `contract-function`, `counter` | solver | no Broken |
| [47](../../verification/rules/47.graphql) | A limit that callers set to protect themselves is kept (smallest amount, highest fee, latest date). | `contract-function` | solver | not read |
| [48](../../verification/rules/48.graphql) | People can get their own money out, or end the contract, in every state. | `contract-function` | solver | Broken: 1 real |
| [71](../../verification/rules/71.graphql) | A partial update leaves the fields it does not name as they were. | `route`, `copy` | solver | not read |
| [76](../../verification/rules/76.graphql) | What is encoded, saved or sent is read back as the same thing, by older and newer versions too. | `chain-entry`, `bytes` | solver | not read |
| [83](../../verification/rules/83.graphql) | Input from outside is within the range that later code assumes, or is refused before anything is changed. | `route` | solver | not read |
| [96](../../verification/rules/96.graphql) | An inherited or library function opens up nothing that the contract itself protects. | `contract-function` | graph only |  |
| [102](../../verification/rules/102.graphql) | Code that runs on every block cannot stop the chain, and its work has a limit. | `chain-entry` | solver | not read |
| [103](../../verification/rules/103.graphql) | The same input gives the same result on every machine and at every replay, whatever the clock, random numbers, the order of a map or local settings. | `chain-entry` | solver | not read |
| [104](../../verification/rules/104.graphql) | What needs a vote cannot be done without one. | `contract-function` | solver | Broken: 3 false |
| [108](../../verification/rules/108.graphql) | A query changes nothing. | `chain-entry` | solver | not read |
| [120](../../verification/rules/120.graphql) | In each state only what is allowed there happens: a message is accepted, or a function run, only in its phase and time. | `contract-function` | solver | Broken: 3 false |
| [127](../../verification/rules/127.graphql) | "Done" is reported only when every item is done. | `job` | solver | not read |
| [150](../../verification/rules/150.graphql) | Two requests handled at the same time give what one after the other would give. | `route` | solver | not read |
| [173](../../verification/rules/173.graphql) | The same message, job or request arriving a second time has no second effect. | `job` | solver | not read |
| [177](../../verification/rules/177.graphql) | A message is acknowledged only after its work is done and stored, and it is always acknowledged or given back. | `job` | solver | not read |
| [184](../../verification/rules/184.graphql) | A message that fails every time ends up where somebody sees it, and does not hold up the others. | `job` | solver | not read |

## Checks and secrets

| Number | Rule | Target | Answered by | Broken locations read in source |
|---|---|---|---|---|
| [8](../../verification/rules/8.graphql) | A signature or token is verified before its content is used, and the result decides what happens. | `signature` | solver | no Broken |
| [9](../../verification/rules/9.graphql) | We choose the key, the issuer and the signature method; the message does not. | `signature` | solver | no Broken |
| [13](../../verification/rules/13.graphql) | When access ends (expiry, logout, password change, block), every session, token and open connection loses it at once. | `signature`, `check` | solver | Broken: 3 false |
| [14](../../verification/rules/14.graphql) | The signature covers everything the code relies on afterwards. | `signature` | solver | no Broken |
| [15](../../verification/rules/15.graphql) | A token works only for the purpose and the client it was made for. | `signature` | solver | Broken: 3 false |
| [16](../../verification/rules/16.graphql) | The result of a check is used, and if the check fails or cannot run, the answer is no. | `check` | solver | no Broken |
| [17](../../verification/rules/17.graphql) | What was checked is what gets used: the same object, the same address, the same request. | `check` | solver | Broken: 1 real |
| [18](../../verification/rules/18.graphql) | A check asks for the correct permission, and for every permission that is needed. | `check` | solver | Broken: 2 false |
| [25](../../verification/rules/25.graphql) | What serves only testing or debugging is not accepted in operation, also when the other side brings it. | `protection` | solver | not read |
| [26](../../verification/rules/26.graphql) | A one-time proof (code, token, nonce, signed permission) is accepted once, only before it expires, only for what and from whom it was meant, and testing and marking it are a single step. | `signature` | solver | no Broken |
| [27](../../verification/rules/27.graphql) | Tokens and keys cannot be guessed: they come from a random source made for secrets. | `secret` | solver | not read |
| [28](../../verification/rules/28.graphql) | Keys and passwords are not in the code, not guessable, and not chosen by a request. | `secret` | solver | not read |
| [29](../../verification/rules/29.graphql) | A secret is sent only to the host it is meant for. | `secret`, `service-call` | solver | not read |
| [30](../../verification/rules/30.graphql) | The certificate and the host name of the other side are checked. | `protection` | solver | not read |
| [31](../../verification/rules/31.graphql) | Cryptographic methods, lengths and modes are strong enough, and a weak one that is offered is refused. | `secret` | solver | not read |
| [32](../../verification/rules/32.graphql) | A number that may be used only once (a nonce) is never used twice with the same key. | `secret` | solver | not read |
| [33](../../verification/rules/33.graphql) | Passwords are stored with a slow hash and a salt. | `secret` | solver | not read |
| [34](../../verification/rules/34.graphql) | A signature or key has only one valid form. | `signature` | solver | not read |
| [35](../../verification/rules/35.graphql) | Neither the answer nor the time it takes shows whether a name or a secret was right. | `secret` | solver | not read |
| [39](../../verification/rules/39.graphql) | The protections a library offers are switched on. | `protection` | graph only |  |
| [249](../../verification/rules/249.graphql) | A switch that turns a protection off is off wherever the program really runs. | `protection`, `setting` | graph only |  |

## State

| Number | Rule | Target | Answered by | Broken locations read in source |
|---|---|---|---|---|
| [42](../../verification/rules/42.graphql) | What leaves one place arrives in the other, and a total equals the sum of its parts (money, shares, stock, quota). | `counter` | solver | Broken: 2 false |
| [46](../../verification/rules/46.graphql) | An amount of zero or less is refused or does no harm. | `counter` | graph only |  |
| [50](../../verification/rules/50.graphql) | What the code says is possible (a limit, a preview) is possible, and in the same amount. | `counter` | solver | not read |
| [51](../../verification/rules/51.graphql) | Work that was used is counted and paid for, also when it fails. | `counter` | solver | no Broken |
| [52](../../verification/rules/52.graphql) | No more is given than there is: a number with a limit (balance, stock, places, quota) never falls below zero or passes its limit, also when two take at once. | `counter` | solver | no Broken |
| [53](../../verification/rules/53.graphql) | The count of what is in use equals what is in use: every up has exactly one down, on every way. | `counter` | solver | no Broken |
| [72](../../verification/rules/72.graphql) | A write touches only the rows it is meant for, never all of them. | `table` | graph only |  |
| [77](../../verification/rules/77.graphql) | What is stored in a column comes back the same (type, time zone, precision, missing or empty). | `table` | graph only |  |
| [78](../../verification/rules/78.graphql) | A change of the stored format reaches every row, and rows in the old format are still read correctly. | `table` | graph only |  |
| [84](../../verification/rules/84.graphql) | All code that reads a fixed set of values knows every one of them, and a value that nobody handles is refused, or ignored on purpose. | `status` | graph only |  |
| [85](../../verification/rules/85.graphql) | Code that reads a status takes each value for what it means: waiting or failed does not count as done. | `status` | solver | no Broken |
| [87](../../verification/rules/87.graphql) | A number or text turned into a value of a fixed set is really one of the set. | `status` | solver | not read |
| [90](../../verification/rules/90.graphql) | A clock reading is never used as an identifier, or to order events between machines. | `clock` | solver | no Broken |
| [91](../../verification/rules/91.graphql) | Dates and times are computed in the right time zone, also when the clocks change and at the end of a month. | `clock` | solver | no Broken |
| [93](../../verification/rules/93.graphql) | Nothing is cut off silently (a long password, name, text or list). | `table` | solver | no Broken |
| [110](../../verification/rules/110.graphql) | What may happen or exist only once (start, set-up, payment, account, upgrade) does so once, however often it is called and also when many come at the same time, and nobody goes on before the first has finished. | `variable` | solver | Broken: 1 real, 1 false |
| [111](../../verification/rules/111.graphql) | When many try to make the same thing at once, one thing results, and all go on with that one. | `variable` | solver | Broken: 1 false |
| [112](../../verification/rules/112.graphql) | The key of a stored value contains everything the value depends on, so that nobody gets somebody else's entry. | `cache` | graph only |  |
| [113](../../verification/rules/113.graphql) | What is meant for one person never comes out of a cache or an object shared by many. | `cache` | solver | no Broken |
| [114](../../verification/rules/114.graphql) | Two different things never get the same key, id or name, and one thing never gets two. | `table` | graph only |  |
| [115](../../verification/rules/115.graphql) | A key is built in the same form when it is stored, looked up and removed. | `cache` | graph only |  |
| [116](../../verification/rules/116.graphql) | A status, phase or kind goes only through the allowed steps (paid, then shipped, never back), and a final one is never left. | `status` | solver | no Broken |
| [117](../../verification/rules/117.graphql) | No status is a dead end: from every one that is not final there is a way on, also after a failure, a cancel or a restart. | `status` | solver | Broken: 1 false |
| [118](../../verification/rules/118.graphql) | Undoing a step takes back exactly what the step did. | `changing-type` | solver | no Broken |
| [119](../../verification/rules/119.graphql) | A number that may only rise never falls or starts again (sequence, nonce, version, cursor). | `counter` | solver | no Broken |
| [121](../../verification/rules/121.graphql) | Nothing more is done with something in an end state (cancelled, written off, expired). | `status` | solver | no Broken |
| 122 | What is begun, taken or opened (lock, transaction, file, connection, timer, memory) is ended on every way out, also after a failure. | `opened` | built into the generator | not read |
| [123](../../verification/rules/123.graphql) | What was taken once is given back only once, and only if it was taken. | `opened` | solver | no Broken |
| [124](../../verification/rules/124.graphql) | Only the owner ends a thing (transaction, stream, connection); code that was only lent it leaves it open. | `opened` | solver | no Broken |
| [125](../../verification/rules/125.graphql) | An object is used only between its start and its end: not before it is opened, not after it is closed or given back. | `opened` | solver | no Broken |
| [126](../../verification/rules/126.graphql) | What is announced as done, ready, closed or paid (a flag, a status, an event, a reply) is already true and stored, and is taken back if it fails. | `status` | solver | no Broken |
| [128](../../verification/rules/128.graphql) | A flag such as "done", "started" or "paused" is set on every way it speaks of, and reset before the next round. | `status` | solver | no Broken |
| [129](../../verification/rules/129.graphql) | What goes back into a pool, or serves the next request, carries nothing over from the previous user. | `changing-type` | solver | no Broken |
| [130](../../verification/rules/130.graphql) | What is changed for a while is put back to its former value on every way out. | `changing-type` | solver | Broken: 1 false |
| [131](../../verification/rules/131.graphql) | Changes that belong together (a list and its count, a value and its expiry, an order and its items) are made together or not at all, and nobody sees one of them new and the other old. | `changing-type`, `transaction` | solver | no Broken |
| [132](../../verification/rules/132.graphql) | After every operation a data structure is still intact (sorted, linked both ways, size equal to content). | `changing-type` | solver | not read |
| [133](../../verification/rules/133.graphql) | Everybody who needs to hear of a change hears of it. | `changing-type` | solver | Broken: 1 real, 2 false |
| [134](../../verification/rules/134.graphql) | Nothing that cannot be taken back (message, call, file) happens inside a transaction, which may be rolled back or run again. | `transaction` | solver | not read |
| [135](../../verification/rules/135.graphql) | All statements meant for a transaction run inside it, none beside it. | `transaction` | solver | not read |
| [136](../../verification/rules/136.graphql) | A cached value, or one computed from others, is renewed or dropped whenever its source changes. | `cache` | solver | not read |
| [137](../../verification/rules/137.graphql) | Only complete and checked results go into a cache, never a failure or half an answer. | `cache` | solver | not read |
| [138](../../verification/rules/138.graphql) | What has expired, was deleted or is switched off is not accepted and not shown, and the times compared share one clock, time zone and unit. | `clock` | solver | not read |
| [139](../../verification/rules/139.graphql) | What is stored is also read where it should decide something. | `table` | graph only |  |
| [140](../../verification/rules/140.graphql) | What is deleted is gone everywhere: no row, index, route, session, copy or file still points to it. | `table` | solver | Broken: 1 false |
| [141](../../verification/rules/141.graphql) | Nobody gets hold of an object before everything it needs is set. | `changing-type` | solver | not read |
| [142](../../verification/rules/142.graphql) | Set-up has run before first use, however the object is made and in whatever order the modules load. | `changing-type`, `variable` | solver | not read |
| [143](../../verification/rules/143.graphql) | A list or object that a type keeps for itself is not changed through a reference it gave out, was given, or shares with a copy. | `changing-type` | solver | not read |
| [146](../../verification/rules/146.graphql) | What was tested still holds when the code acts on it (limit, balance, permission, existence), though others run or a wait lies in between. | `variable` | solver | not read |
| [147](../../verification/rules/147.graphql) | Of two changes to one value at the same time, none is lost. | `table` | solver | Broken: 2 false |
| [149](../../verification/rules/149.graphql) | A decision rests on the present value, not on one read earlier. | `variable` | solver | Broken: 3 false |
| [178](../../verification/rules/178.graphql) | The mark "processed up to here" never passes something that is not done yet. | `counter` | solver | not read |
| [179](../../verification/rules/179.graphql) | After a lost connection everything is as before: signed in again, nothing missed, nothing registered twice. | `opened` | solver | not read |
| [187](../../verification/rules/187.graphql) | A dead connection is noticed. | `opened` | solver | not read |
| [188](../../verification/rules/188.graphql) | All pools together stay under what the other side takes (connections, requests), and none has the size zero. | `opened` | solver | not read |
| [199](../../verification/rules/199.graphql) | If a function fails halfway, the state is as before or one that was planned for: the object is still usable, or marked as broken. | `changing-type` | solver | not read |
| [200](../../verification/rules/200.graphql) | After a transaction is rolled back, the program's memory keeps nothing of it. | `transaction` | solver | Broken: 2 false |
| [205](../../verification/rules/205.graphql) | Clean-up runs after the last use, in the right order, not only at the end of a long loop, and its own failure is not lost. | `opened` | solver | not read |
| [212](../../verification/rules/212.graphql) | What the program keeps has an upper limit, or shrinks again, also when it all comes from one sender. | `cache` | graph only |  |
| [234](../../verification/rules/234.graphql) | Every branch has its effect, once: none falls through into the next or skips what follows. | `status` | solver | not read |
| [239](../../verification/rules/239.graphql) | One decision uses one reading of the clock. | `clock` | solver | not read |
| [257](../../verification/rules/257.graphql) | Every table and column in use exists after each schema change, and the version still running can live with the change. | `table` | graph only |  |

## At the same time

| Number | Rule | Target | Answered by | Broken locations read in source |
|---|---|---|---|---|
| [145](../../verification/rules/145.graphql) | The guard against re-entry stays closed the whole time, however the object was made. | `lock`, `foreign-call` | solver | not read |
| [151](../../verification/rules/151.graphql) | State shared by several tasks is always used under the same lock, or in a single step. | `lock` | solver | Broken: 1 false |
| [152](../../verification/rules/152.graphql) | What a lock protects is not handed out and used after the lock is released. | `lock` | solver | Broken: 2 false |
| [153](../../verification/rules/153.graphql) | Tasks that must keep each other out take the same lock, not each a lock of its own. | `lock` | graph only |  |
| [155](../../verification/rules/155.graphql) | Only the current holder of a lease acts, and only the holder gives it back. | `lock` | solver | no Broken |
| [156](../../verification/rules/156.graphql) | What arrives late or twice (an answer, a message) does not bring back an older state, nor write into something already closed. | `task` | solver | no Broken |
| 157 | Locks are always taken in the same order, and none is taken again by the task that already holds it. | `lock` | built into the generator | not read |
| 158 | No task waits, while it holds a lock, for something that may never come (an answer, a receiver, a program, foreign code). | `lock` | built into the generator | not read |
| [162](../../verification/rules/162.graphql) | A timer, schedule or subscription runs as often as intended, and stops when it is cancelled or what it serves is gone. | `task` | solver | Broken: 3 false |
| [163](../../verification/rules/163.graphql) | Work started in the background (task, thread, process) is waited for or told to stop, and it ends when told. | `task` | solver | Broken: 2 real, 3 false |
| [165](../../verification/rules/165.graphql) | Everything sent between parts of the program is received, and nobody waits forever for a partner that has gone. | `channel` | solver | no Broken |
| 166 | Nothing is sent after the close, and only one side closes, once. | `channel` | built into the generator | not read |
| [167](../../verification/rules/167.graphql) | How much runs, is lent out or is open at the same time is limited, and the limit is kept. | `task` | solver | Broken: 2 false |
| [168](../../verification/rules/168.graphql) | Nothing is written under a read lock, and code that changes to the write lock allows for changes made in between. | `lock` | solver | Broken: 1 false |
| [170](../../verification/rules/170.graphql) | When a queue is full, what is thrown away is noticed, or thrown away on purpose. | `channel` | graph only |  |
| [171](../../verification/rules/171.graphql) | Code that runs later sees the values that were meant, not those a loop or another task has written since. | `task` | solver | no Broken |
| [180](../../verification/rules/180.graphql) | Messages are handled in the order they were sent, where the order matters. | `channel`, `job` | solver | no Broken |
| [204](../../verification/rules/204.graphql) | A cancel reaches all the work below it and is not swallowed on the way. | `task` | solver | Broken: 2 false |

## To and from outside

| Number | Rule | Target | Answered by | Broken locations read in source |
|---|---|---|---|---|
| [24](../../verification/rules/24.graphql) | Scripts, templates and plug-ins from outside can reach only what they were given. | `built-text` | solver | no Broken |
| [36](../../verification/rules/36.graphql) | An error message shown outside gives away nothing internal. | `built-text`, `route` | solver | no Broken |
| [37](../../verification/rules/37.graphql) | A file that is secret or will be run is closed to other users. | `file` | solver | Broken: 2 false, 1 unclear |
| [38](../../verification/rules/38.graphql) | A temporary file or folder is ours alone: nobody can foresee its name or create it first. | `file` | solver | no locations |
| [61](../../verification/rules/61.graphql) | Text from outside stays a value in a database query and never becomes part of the query itself. | `built-text`, `table` | solver | no Broken |
| [62](../../verification/rules/62.graphql) | When a program is started, text from outside is only an argument, never part of the command, an option or the environment. | `built-text` | solver | not read |
| 63 | Text from outside never becomes program code or a template. | `built-text` | built into the generator | not read |
| [64](../../verification/rules/64.graphql) | Reading data from outside makes only the kinds of objects that are meant. | `bytes` | solver | no Broken |
| [65](../../verification/rules/65.graphql) | A path from outside stays inside its folder, also through archives, uploads and links. | `file` | solver | not read |
| [66](../../verification/rules/66.graphql) | Text is decoded and brought into one form before it is checked, and not changed afterwards. | `text-test` | solver | no Broken |
| [67](../../verification/rules/67.graphql) | A filter catches every spelling of what it forbids. | `text-test` | solver | no Broken |
| [68](../../verification/rules/68.graphql) | A check of a name, path or address matches at its boundaries, not somewhere in the middle. | `text-test` | solver | no Broken |
| [69](../../verification/rules/69.graphql) | A name from outside never reaches an object's inner properties, such as its prototype. | `copy` | solver | not read |
| [70](../../verification/rules/70.graphql) | Reading data from outside does not load anything from elsewhere. | `bytes` | solver | no Broken |
| [73](../../verification/rules/73.graphql) | The server calls only allowed addresses, never inner ones, also after a redirect and after the name is resolved. | `service-call` | graph only |  |
| [74](../../verification/rules/74.graphql) | Text from outside is escaped for the place in the page where it stands. | `built-text` | solver | no Broken |
| [75](../../verification/rules/75.graphql) | Secrets and personal data are not logged, stored in clear or put into an answer. | `built-text`, `secret`, `function` | solver | no Broken |
| [79](../../verification/rules/79.graphql) | Two readers of the same bytes see the same messages, ending at the same place. | `bytes` | solver | no Broken |
| [80](../../verification/rules/80.graphql) | What is reported as saved is on the disk. | `file` | solver | no Broken |
| [81](../../verification/rules/81.graphql) | Broken, cut-off or oversized input is refused cleanly. | `bytes` | solver | not read |
| [82](../../verification/rules/82.graphql) | Only allowed kinds of files are stored, under a name we choose. | `file` | solver | no Broken |
| [86](../../verification/rules/86.graphql) | A copy, conversion or merge carries over everything that matters. | `copy` | graph only |  |
| [88](../../verification/rules/88.graphql) | The browser is redirected only to our own pages or to an allowed address. | `built-text` | solver | no Broken |
| [89](../../verification/rules/89.graphql) | Text from outside cannot end a line or a field in a log, a protocol or a table file. | `line`, `function` | graph only |  |
| [94](../../verification/rules/94.graphql) | Text that is meant literally is not read as a pattern. | `text-test` | solver | not read |
| [148](../../verification/rules/148.graphql) | The file that was tested is the file that is used. | `file` | solver | Broken: 1 real |
| [169](../../verification/rules/169.graphql) | A reader of a file sees the old or the new content, never half of it. | `file` | solver | Broken: 2 real, 1 unclear |
| [174](../../verification/rules/174.graphql) | Trying again does no harm if the first try had worked after all; the tries end, wait in between, start clean, and repeat only what may be repeated. | `service-call` | solver | no Broken |
| [175](../../verification/rules/175.graphql) | When no answer comes, the program assumes neither success nor failure. | `service-call` | solver | no Broken |
| [176](../../verification/rules/176.graphql) | A message tells only of a change that is stored, and every such change is told, also if the program dies in between. | `message` | solver | Broken: 1 false |
| [183](../../verification/rules/183.graphql) | The answer of another service is checked (status, shape, size) before it is used or stored. | `service-call` | solver | Broken: 2 real |
| [185](../../verification/rules/185.graphql) | A failure that keeps repeating is not reported at every try. | `service-call`, `function` | solver | Broken: 1 false |
| [189](../../verification/rules/189.graphql) | Both sides of an exchange mean the same names, fields and types. | `message` | graph only |  |
| [216](../../verification/rules/216.graphql) | A pattern (regular expression) reads any text in reasonable time. | `text-test` | solver | not read |
| [217](../../verification/rules/217.graphql) | How much is taken in from outside (body, unpacked data, picture, page) is limited before it is taken. | `bytes` | solver | no Broken |
| [256](../../verification/rules/256.graphql) | What is downloaded is what was fixed (digest, version, origin). | `service-call` | graph only |  |

## Side by side, and the end

| Number | Rule | Target | Answered by | Broken locations read in source |
|---|---|---|---|---|
| [201](../../verification/rules/201.graphql) | No request, message, job or other input from outside can crash or end the program or the task. | `program-end`, `route` | solver | no Broken |
| [202](../../verification/rules/202.graphql) | On shutdown the program takes nothing new, finishes or gives back what is under way, writes its data, ends things in the order they depend on each other, and is not killed before that. | `program-end`, `program` | solver | Broken: 1 false |
| [203](../../verification/rules/203.graphql) | After a failure that nobody handled, the program ends or recovers; it does not go on half done. | `program-end` | solver | Broken: 1 false |
| [227](../../verification/rules/227.graphql) | What the other functions of a group do (checks, calls, handling of failures), this one does too. | `alike` | solver | no Broken |
| [230](../../verification/rules/230.graphql) | Two ways to do the same thing give the same answer. | `alike` | graph only |  |
| [236](../../verification/rules/236.graphql) | A list that is read as sorted, or in the order of dependence, is in that order. | `order` | solver | no Broken |
| [240](../../verification/rules/240.graphql) | Every implementation keeps what its interface or base class promises. | `alike` | solver | no locations |
| [243](../../verification/rules/243.graphql) | A comparison function given to a sort or a tree gives a proper order: never "before" in both directions. | `order` | solver | no Broken |
| [244](../../verification/rules/244.graphql) | Two objects that are equal have the same hash, do not change while they are keys, and are equal in the sort order too. | `order` | solver | not read |
| [245](../../verification/rules/245.graphql) | A number or name that must be the same in several places is the same. | `alike` | graph only |  |
| [247](../../verification/rules/247.graphql) | Hand-written assembly does what it is meant to do, and leaves memory and stack as the language expects. | `assembly` | solver | not read |

## Contracts

| Number | Rule | Target | Answered by | Broken locations read in source |
|---|---|---|---|---|
| [44](../../verification/rules/44.graphql) | A contract never owes more than it holds. | `contract-state`, `counter` | solver | not read |
| [95](../../verification/rules/95.graphql) | Foreign code never runs on this contract's own storage. | `foreign-call` | solver | not read |
| [97](../../verification/rules/97.graphql) | A price or voting weight read from elsewhere is fresh, comes from a known source, and cannot be manipulated within the same transaction. | `foreign-call` | solver | Broken: 1 false |
| [98](../../verification/rules/98.graphql) | The contract or program that is called is a known one, not one the caller names. | `foreign-call` | solver | not read |
| [99](../../verification/rules/99.graphql) | A deployment sets up, hands over and links the contracts in the right order, and leaves no gap in which somebody else can step in. | `deployment` | solver | Broken: 3 false |
| [100](../../verification/rules/100.graphql) | A key that everybody knows never signs on a real chain, and a trial run sends nothing. | `deployment` | graph only |  |
| [101](../../verification/rules/101.graphql) | The contract on the chain was built from this code, and its owner is the intended one. | `deployment` | graph only |  |
| [105](../../verification/rules/105.graphql) | Each variable of a contract has the place in storage that the proxy and the previous version give it. | `contract-state` | graph only |  |
| [106](../../verification/rules/106.graphql) | The address in the code is the one the program has on that cluster. | `deployment` | graph only |  |
| [107](../../verification/rules/107.graphql) | A contract is set up the same on every chain, except where a difference is intended. | `deployment` | graph only |  |
| [109](../../verification/rules/109.graphql) | What a contract reports in its events is what it did. | `contract-state` | solver | Broken: 1 real, 2 unclear |
| [144](../../verification/rules/144.graphql) | While something is being changed, code it calls cannot come back into it: the new state is written before control is handed over. | `foreign-call` | solver | not read |
| [191](../../verification/rules/191.graphql) | A call to another contract counts as done only when it is shown to have worked. | `foreign-call` | solver | not read |

## Settings, programs, delivery

| Number | Rule | Target | Answered by | Broken locations read in source |
|---|---|---|---|---|
| [154](../../verification/rules/154.graphql) | Several copies of the program running at once do not do the same work twice. | `program`, `task` | solver | not read |
| [161](../../verification/rules/161.graphql) | Two runs of the same timed job do not get in each other's way. | `program`, `job` | solver | not read |
| [248](../../verification/rules/248.graphql) | A missing, empty or wrong setting opens nothing: a protection that is not configured refuses, and this is reported at the start. | `setting` | solver | not read |
| [250](../../verification/rules/250.graphql) | A setting has the effect it promises, on every way through the code. | `setting` | graph only |  |
| [251](../../verification/rules/251.graphql) | A workflow run that a stranger can start gets no secret and no right to write. | `workflow` | graph only |  |
| [252](../../verification/rules/252.graphql) | Text from a stranger never becomes part of a command in a workflow. | `workflow` | graph only |  |
| [253](../../verification/rules/253.graphql) | Secrets go only to code that cannot be changed unnoticed. | `workflow` | graph only |  |
| [254](../../verification/rules/254.graphql) | Something is published only on our own events, after tests and approval. | `workflow` | graph only |  |
| [255](../../verification/rules/255.graphql) | No entry point leads to a library function with a known vulnerability. | `library` | graph only |  |
| [258](../../verification/rules/258.graphql) | The old and the new version can run side by side during an upgrade. | `program` | graph only |  |
| [259](../../verification/rules/259.graphql) | A start that fails halfway ends with an error, and no work is taken before the start is complete. | `program` | solver | not read |
| [260](../../verification/rules/260.graphql) | A program gets work only when everything it needs is ready, and is not restarted only for being busy. | `program` | solver | not read |
| [261](../../verification/rules/261.graphql) | A special value of a setting (0, -1, empty) keeps its meaning up to the place where it is used. | `setting` | graph only |  |
| [262](../../verification/rules/262.graphql) | Settings that are loaded again while the program runs all take effect, and no work under way is lost. | `setting` | solver | not read |
| [263](../../verification/rules/263.graphql) | All code that reads a setting reads it the same way (default, unit, meaning), and the default is the documented one. | `setting` | graph only |  |
| [264](../../verification/rules/264.graphql) | Every value a setting can be given is one the code accepts, a wrong one is refused when it is set, and somebody reads the setting. | `setting` | solver | no Broken |
| [265](../../verification/rules/265.graphql) | Every place that starts the program gives it all the variables it needs. | `program` | graph only |  |
| [266](../../verification/rules/266.graphql) | The program's own limits fit into those it runs under (memory, open files, time). | `program` | graph only |  |
| [267](../../verification/rules/267.graphql) | A setting that a script changes is changed before the program reads it, and what was to be replaced was there. | `setting` | solver | not read |
| [268](../../verification/rules/268.graphql) | A setting given in several places is the same everywhere, or differs on purpose. | `setting` | graph only |  |
| [269](../../verification/rules/269.graphql) | The image that is started is the one built from this code. | `library` | graph only |  |
| [270](../../verification/rules/270.graphql) | A container does not run as root without need. | `program` | graph only |  |
| [271](../../verification/rules/271.graphql) | What is shipped is compiled with the same checks it was tested with. | `library` | graph only |  |
| [272](../../verification/rules/272.graphql) | The library versions used are the locked ones and fit the range asked for, and shipped code uses no library meant for tests. | `library` | graph only |  |
| [273](../../verification/rules/273.graphql) | Loading a package has no effect outside the program. | `program` | solver | Broken: 3 real |
| [274](../../verification/rules/274.graphql) | A part of a library that the program has its own version of is used everywhere the library holds such a part. | `library` | graph only |  |

## The rest of the code

| Number | Rule | Target | Answered by | Broken locations read in source |
|---|---|---|---|---|
| [45](../../verification/rules/45.graphql) | In a sum or a count, nothing is counted twice and nothing is left out. | `function`, `counter`, `table` | solver | no Broken |
| [49](../../verification/rules/49.graphql) | A rate, tax, discount or fee is applied once, and to the right base. | `function` | solver | not read |
| [54](../../verification/rules/54.graphql) | Two numbers that are added, compared or passed on have the same unit, scale and currency (seconds, milliseconds, cents, shares, decimals). | `function` | solver | no Broken |
| [55](../../verification/rules/55.graphql) | What is lost by rounding is known and goes to the intended side, never to the caller of a contract, and the parts add up to the whole. | `function` | solver | no Broken |
| 56 | The result of adding, multiplying, shifting or converting a number fits its type, or wraps on purpose, in the shipped build as in the tested one. | `function` | built into the generator | not read |
| [57](../../verification/rules/57.graphql) | Missing, zero, empty and false are kept apart where they mean different things. | `function` | solver | no Broken |
| [58](../../verification/rules/58.graphql) | A value exactly at a limit falls on the intended side, in the same way wherever that limit is tested. | `function` | graph only |  |
| 59 | Nothing is divided by zero. | `function` | built into the generator | not read |
| [60](../../verification/rules/60.graphql) | Values that mean the same compare as equal, and others do not (texts, objects, references, floating-point numbers). | `function` | solver | no Broken |
| [92](../../verification/rules/92.graphql) | Text is cut, counted and limited in the intended unit, never inside a character. | `function` | solver | no Broken |
| [159](../../verification/rules/159.graphql) | A thread that serves others (event loop, screen, small pool) never blocks. | `function` | solver | no Broken |
| [160](../../verification/rules/160.graphql) | A task that waits for another part of the program is woken when the thing has happened, also when it failed, and no wake-up is lost because it came too early. | `function` | solver | no Broken |
| [164](../../verification/rules/164.graphql) | The result of an asynchronous call is awaited before it is used, and its failure is handled. | `function` | solver | no Broken |
| [172](../../verification/rules/172.graphql) | The result does not depend on the order in which things happen to arrive (from a map, from tasks, from several channels). | `function`, `task` | solver | no Broken |
| [182](../../verification/rules/182.graphql) | Every wait ends: there is a limit on the whole wait, for something outside or for another part of the program. | `function` | solver | Broken: 3 false |
| [186](../../verification/rules/186.graphql) | Time limits that depend on each other fit together: the inner one ends before the outer one, with all its tries, and a heartbeat comes before the listener gives up. | `function` | solver | no Broken |
| [190](../../verification/rules/190.graphql) | A failure is reported to somebody who can act on it or try again, and does not look like a good answer. | `function` | solver | no Broken |
| [192](../../verification/rules/192.graphql) | A result that is reported as good is there: "nothing, and no error" is not taken for success. | `function` | solver | no locations |
| [193](../../verification/rules/193.graphql) | What is used instead after a failure is no weaker than the first choice. | `function` | solver | no Broken |
| [194](../../verification/rules/194.graphql) | A failure is recognised for what it is ("not there" is not "could not ask"). | `function` | solver | no Broken |
| [195](../../verification/rules/195.graphql) | The error that is tested and returned is the one the last call gave. | `function` | solver | no Broken |
| [196](../../verification/rules/196.graphql) | A result that says how far a call got is looked at (a count, "ok", a new value). | `function` | solver | Broken: 2 real, 4 false |
| [197](../../verification/rules/197.graphql) | After a failure, nothing is done that needed the success. | `function` | solver | no Broken |
| [198](../../verification/rules/198.graphql) | One bad item, or one receiver that refuses, does not stop the others. | `function`, `job`, `foreign-call` | solver | Broken: 3 false |
| 206 | Reading or cutting a list, or taking its last element, stays inside its length, also when the list is empty. | `function` | built into the generator | not read |
| [207](../../verification/rules/207.graphql) | What is written fits into the place it is written to. | `function` | solver | no Broken |
| [208](../../verification/rules/208.graphql) | Memory is filled before it is read. | `function` | solver | no Broken |
| 209 | A value is there when it is used (not nil, null, None or undefined), and a map is made before it is written. | `function` | built into the generator | not read |
| [210](../../verification/rules/210.graphql) | The test comes before the use. | `function` | solver | no Broken |
| [211](../../verification/rules/211.graphql) | The test looks at the value that is used afterwards. | `function` | solver | Broken: 1 real |
| [213](../../verification/rules/213.graphql) | A limit counts the whole, not only each piece. | `function` | solver | no Broken |
| [214](../../verification/rules/214.graphql) | A limit holds on every way by which the same thing can come in. | `function` | solver | no Broken |
| [215](../../verification/rules/215.graphql) | The work for one request grows no faster than the request. | `function`, `route` | solver | no Broken |
| 218 | A computed size is right, not negative, and does not overflow before memory is taken by it. | `function` | built into the generator | not read |
| [219](../../verification/rules/219.graphql) | Every loop comes nearer to its end with each round, and an outsider cannot raise the number of rounds at will. | `function` | solver | no Broken |
| [221](../../verification/rules/221.graphql) | A pointer, iterator, position or part of a collection is not used after the collection or memory has changed or moved. | `function` | solver | no Broken |
| [222](../../verification/rules/222.graphql) | A value that is taken for a certain type is of that type. | `function` | solver | Broken: 3 false |
| [223](../../verification/rules/223.graphql) | Callers give a function what it asks for: arguments, state, order of calls. | `function` | solver | no Broken |
| [224](../../verification/rules/224.graphql) | Every element of a list is handled, none twice, also when one fails or the list is read page by page. | `function` | solver | no Broken |
| [225](../../verification/rules/225.graphql) | First and last are treated right: nothing left out, nothing twice, nothing beyond the end. | `function` | graph only |  |
| [226](../../verification/rules/226.graphql) | A collection is not changed while it is gone through. | `function` | solver | no Broken |
| [232](../../verification/rules/232.graphql) | A function does what its comment promises. | `function` | graph only |  |
| [233](../../verification/rules/233.graphql) | A flag or option does what its name says when it is true, not the opposite. | `function` | graph only |  |
| [235](../../verification/rules/235.graphql) | A comparison compares two different things, not a value with itself. | `function` | graph only |  |
| [238](../../verification/rules/238.graphql) | A default value is the same at every call. | `function` | solver | Broken: 1 false |
| [241](../../verification/rules/241.graphql) | Every argument reaches the parameter it is meant for, and none that is needed is missing. | `function` | graph only |  |
| [242](../../verification/rules/242.graphql) | Every condition can come out true and can come out false. | `function` | graph only |  |
| [246](../../verification/rules/246.graphql) | Code that somebody relies on is really run: some entry point leads to it. | `function` | graph only |  |

## No target

No list of the graph finds the things that these 7 rules are about, so they belong to no target and to no category. `searched.json` in `verification/kinds/` says what to look for. Those of them with a solver rule file begin at functions that the file names.

| Number | Rule | Target | Answered by | Broken locations read in source |
|---|---|---|---|---|
| [21](../../verification/rules/21.graphql) | What a person approved is exactly what is carried out. | none | solver | no Broken |
| [181](../../verification/rules/181.graphql) | A decision by vote counts enough votes, valid and from different voters, and a lost vote is not counted. | none | solver | not read |
| [220](../../verification/rules/220.graphql) | A function that calls itself comes to an end, and an outsider cannot make it go as deep as they like. | none | graph only |  |
| [228](../../verification/rules/228.graphql) | A protection that was there before is still there. | none | graph only |  |
| [229](../../verification/rules/229.graphql) | What callers outside rely on stays as it is. | none | graph only |  |
| [231](../../verification/rules/231.graphql) | A function with a known definition (a formula, a rule of a protocol) gives what the definition says. | none | solver | not read |
| [237](../../verification/rules/237.graphql) | Values that are combined have matching properties (shape, kind of number, place in memory, character set). | none | graph only |  |

## Targets

A **target** is a class of things that a rule is about. There are 39. Each has a file `<name>.json` in `verification/kinds/`; the title below comes from it.

| Target | What it is | Category |
|---|---|---|
| `route` | Route | Ways in |
| `job` | Job, consumer of messages, command | Ways in |
| `contract-function` | Function of a contract that everybody can call and that changes something | Ways in |
| `chain-entry` | What a chain runs: message, query, block hook, start, upgrade | Ways in |
| `check` | Check: a function that says yes or no | Checks and secrets |
| `signature` | Token or signature that is made or checked | Checks and secrets |
| `secret` | Secret, key, random value | Checks and secrets |
| `protection` | Switch of a protection | Checks and secrets |
| `table` | Table or key space | State |
| `transaction` | Transaction of a database, or function run in one | State |
| `status` | Field with a fixed set of values, or a flag | State |
| `changing-type` | Type whose fields change after it is made | State |
| `variable` | Variable of the program, or thing made at first use | State |
| `cache` | Cache or kept collection | State |
| `counter` | Counter, amount, position | State |
| `opened` | Thing that is opened (file, connection, timer, listener) | State |
| `clock` | Decision that asks the clock | State |
| `lock` | Lock or lease | At the same time |
| `task` | Started or planned task | At the same time |
| `channel` | Channel or queue | At the same time |
| `service-call` | Call to another service | To and from outside |
| `message` | Message sent to somebody | To and from outside |
| `file` | File or folder | To and from outside |
| `bytes` | Reader or writer of bytes | To and from outside |
| `built-text` | Text that becomes a command, a query, a page or an address | To and from outside |
| `line` | Text from outside that is put into a line | To and from outside |
| `text-test` | Test on a text, or its cleaning | To and from outside |
| `copy` | Copy or conversion of an object | To and from outside |
| `program-end` | Place where the program can end, or where a crash is caught | Side by side, and the end |
| `alike` | Group of look-alikes, interface, constant written twice | Side by side, and the end |
| `order` | Order or equality of a type | Side by side, and the end |
| `assembly` | Block of assembly | Side by side, and the end |
| `foreign-call` | Call to another contract | Contracts |
| `contract-state` | State variable of a contract, or event | Contracts |
| `deployment` | Deployment to a chain | Contracts |
| `setting` | Setting | Settings, programs, delivery |
| `program` | Program as it is run | Settings, programs, delivery |
| `workflow` | Workflow that builds, tests or publishes | Settings, programs, delivery |
| `library` | Library, build, image | Settings, programs, delivery |
| `function` | Function: its conditions, loops, arithmetic, what it reaches into, its failures, waits and log lines | The rest of the code |

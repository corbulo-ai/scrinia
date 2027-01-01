# Languages and frameworks

| Language | Needs on the machine |
|---|---|
| Go | nothing |
| TypeScript, JavaScript | nothing |
| Rust | nothing |
| Solidity | nothing |
| Python | Python 3.10 to 3.14 |
| Java | a JDK 21 |
| Ruby | Ruby 3.4 |
| C, C++ | clang 14 with its development headers (Debian and Ubuntu: `clang-14 llvm-14-dev libclang-14-dev`; macOS: `brew install llvm@14`) |

The program is used to parse and resolve the code. The code itself is never run, and nothing is built or installed.

C and C++ are read without a build. A header that is not there, a library's or one `configure` makes, leaves open what it
declares: in C, the code around those names is read, and each place that could not be is a gap; in C++, a function that uses
one is a gap as a whole. The run says how many functions and which headers. A `compile_commands.json` names the directories
to look in.

Also read: SQL migrations, Dockerfiles, compose files, Kubernetes manifests, GitHub workflows, makefiles, shell scripts,
environment files, systemd units, Procfiles, `package.json`, `go.mod`, `Cargo.toml`, `foundry.toml` and Hardhat
configurations.

## Rules for libraries

What a library function does is stated by rules in `internal/catalog`: its effect, what its result is made of, whether it
registers a route or starts a job. There are rules for the standard libraries, and for these:

| | |
|---|---|
| HTTP, Go | net/http, gin, echo, chi, fiber, gorilla/mux, httprouter |
| HTTP, JavaScript | express, fastify, NestJS, Next.js, koa-router |
| HTTP, Python | Flask, FastAPI, Starlette, Django |
| HTTP, Rust | axum, actix-web |
| HTTP, Java | Spring MVC and WebFlux by annotations; JAX-RS (`jakarta.ws.rs` and `javax.ws.rs`): RESTEasy, Quarkus REST, Jersey, Dropwizard |
| HTTP, Ruby | Rails, Grape, Sinatra (modular applications), GraphQL Ruby |
| Jobs and messages | Celery, RQ, Dramatiq, Huey, APScheduler, Sidekiq, Active Job, Spring listeners (JMS, RabbitMQ, Kafka) and `@Scheduled`, asynq, cron, BullMQ, Kafka, NATS, Pub/Sub, Temporal |
| Databases | database/sql, pgx, Redis, Python DB-API, sqlx, diesel, rusqlite, libpqxx, JavaScript SQL drivers and ORMs, Active Record; in Java Spring Data's repositories, JPA's EntityManager and JdbcTemplate |
| Checks that throw | Guava `Preconditions`, `Objects.requireNonNull` (Java) |
| Logging (effect `Log`) | zerolog, zap, logrus, klog, glog, hclog, logr, go-kit, the loggers of go-ethereum and CometBFT; winston, pino, bunyan, log4js, loglevel; Python logging, loguru, structlog; java.util.logging, SLF4J; Ruby Logger |
| Document stores | Elasticsearch and OpenSearch: the clients of Go, JavaScript, Python and Ruby |
| Commands and settings | cobra, urfave/cli, pflag, viper, godotenv |
| Contracts | OpenZeppelin, Foundry, Hardhat, Anchor, Cosmos SDK |

A library with no rule is not an error: a call into it is in the graph with its name, and what it does is a gap. A
question of what the code stores, sends or starts (`ops(effect: [Store])`, `collections`) is therefore not complete where
such calls are, and says how many there are and of which libraries. No gap are the calls into a library whose source was
read to the end, into a few that are known to keep nothing (`internal/catalog/stdlib`), and into the language's own
standard library, but for its parts that do what is asked: `sqlite3` or `PStore` for stored data, and `smtplib` or
`Net::HTTP` for the network. In C a function of the C library and one of another library have the same kind of name: the
functions of ISO C and POSIX are known one by one, and a call of any other is a gap. `read` and `write` are a gap too for
files and the network, because the call does not say what its descriptor is of; a `FILE` counts as a file, but for `stdin`,
`stdout` and `stderr` where the call names them.

The names come from the C library's headers of the machine, and Apple's differ from glibc's where it does not change
what the program does, so the answer is the same on both. The standard streams are named as the program names them
(C11 7.21.1's `stdin`, `stdout` and `stderr` are macros), whatever variable a library keeps them in: Apple's `stdio.h`
keeps the standard error stream in `__stderrp`, and a read of `stderr` is a read of `c.stderr` there as on Linux. Apple's
headers define `_FORTIFY_SOURCE` on by default, and make `strcpy`, `memcpy`, `strcat`, `memset`, `sprintf`, `snprintf`
and the like the compiler's checked forms of themselves (`__builtin___strcpy_chk` with the size of the destination); a
call is read as the plain function, and what the compiler added is left out. `htons`, `htonl`, `ntohs` and `ntohl` are
macros there that end in a call of libkern's inline byte swaps (`_OSSwapInt16`, `_OSSwapInt32`), which are known to only
compute. The tests read their C programs under this system's headers and under fixture headers that state Apple's forms
(`internal/lang/c/testdata/apple-headers`).

## Known limits

- C: a compiler's checked form of a library function (`_FORTIFY_SOURCE`, on by default in Apple's headers: a `strcpy` the
  headers make `__builtin___strcpy_chk(dst, src, size)`) is read as the plain function. The check it adds, which ends the
  program where the destination is too small, is not modelled.
- Spring's functional routes, and routes of Micronaut, classic Sinatra, Roda, Hanami, Hono, hapi, restify, polka, Elysia,
  aiohttp, Tornado, Bottle, Falcon, Sanic, Litestar, Pyramid, Beego, Iris, go-restful, fasthttp/router, Rocket, utoipa-axum,
  warp and poem are not read. A list of routes is then not complete, and names the files to read.
- Routes registered with a router of the program's own, or with one of the libraries above, are listed by the form of the
  call: a method that is given a constant path and a function, at five places or more. `ownRouter: true` marks them,
  `options` are the values given beside the path (required privileges, access), and `middleware` is not read for them.
  A client whose calls have the same form is listed too; a registration of another form is not. The list says so in its gaps.
- Prisma's client is written by `prisma generate` and is in no checkout. Its declarations are made here from `schema.prisma`, so that the
  client is known in a transaction, a parameter, a field or an extended client, and each call is the statement it sends: tables
  and columns by their names in the database, relations in `where`, `include` and `select`, rows written with a row
  (`create`, `connect`). The schema also gives the tables where there are no migrations. Of `$queryRaw` the text is read where it is whole;
  `$queryRawUnsafe` with a computed text is a gap. Where nobody says what the client is an object of, as in `ctx.db.apiKey.findMany()`
  of a router whose library isn't in the checkout, the names of a model and an operation say it: `storeTouches { byName }` is then true.
  A `where` that is put together elsewhere leaves the conditions open (`builtText`).
- Tables declared in code and not in SQL, as in a Rails `schema.rb` or a Django model, are not read as stored data. Neither
  is what a program stores through an object mapper without a rule, or through a layer of its own that the graph can't
  follow. `storeFields` and `collections` are then not complete: a gap counts such calls and names their libraries, and
  `collections` of a function names each call. With `-layer` you can say which calls are such a layer
  ([asking questions](graphql.md#stored-data)).
- What stands in front of a route: `front` has what certainly runs, a library's too, and of each whether it can refuse the request
  (`refuses`) and where. A logger does not; a check of the size of the body does as well as one of the user: read the lines. Of a
  library's own middleware it is known for the common ones of Django, Django REST framework, Starlette, chi, gin, echo, Express and
  tower-http, and null for others. Not read, and then told in `middlewareOpen`: a Django `MIDDLEWARE` list changed by a method
  call, `get_permissions`, `configure` of NestJS, a hook that a plugin adds for its parent (`fastify-plugin`) or that a directory puts
  there (`@fastify/autoload`), `Depends()` without an argument, routes that a list collects before a Starlette application gets it, a
  Next.js middleware file.
- JAX-RS: a route has its whole path, through the methods with a `@Path` and no verb that give the object that serves the rest. They stand
  in `front`, as the request filters do. Where such a method gives an object that is not known, one route without a handler says so.
  Not read: the path the whole application is under (`@ApplicationPath`, `quarkus.rest.path`), what a resource's fields or a `@BeanParam`
  object are given of the request, resources registered by code (`Resource.builder`), verbs of the program's own (`@HttpMethod`), and what
  a server puts in front by other means than JAX-RS, such as Vert.x handlers. A servlet filter of the program is named in `middlewareOpen`.
- Spring: the paths of the configuration are written as the source has them (`${app.path}`), and the path the whole application is
  under (`server.servlet.context-path`, `spring.webflux.base-path`) is not in a route's path. Of the security chain the rules by
  path are read, and the filters that are put into it; `refuses` of a rule is true when it asks for anything. The first rule that
  matches decides; where a variable of the route's path stands against a word of a pattern, each rule that may is named as open. What
  belongs to one program is told by the module (the folder above `src`): what stands in another is named as open. What a library on
  the class path puts in front by itself is not read: a route of a program without a chain of its own is never complete.
- Django routes to class-based views (`View.as_view()`) are listed without their handler, so what a request reaches is not
  followed there.
- Files, programs that are started and the network are effects of Go's, Python's, Ruby's, Rust's and JavaScript's standard
  libraries; of Java's, files and programs are, and the network is a gap. In Python and Ruby a method is known where the source says what it is called on: `open(p).read()`,
  `Path(p) / name`, `File.open(p) { |f| f.read }`. On a value of unknown class (`f.read()` of a parameter without a type)
  it is a gap.
- Whether a shell reads a command (`CommandLine`) is told by the call: `shell=True`, `os.system`, `exec` in Node, one
  text in Ruby's `system`, the option `shell` of Node's `spawn`, and of execa and cross-spawn. Where a variable decides it,
  both `Command` and `CommandLine` are said. A call through `promisify(exec)` is a gap: what it calls is not known.
- Rails and Grape: a route that a library adds by a call of its own (`devise_for`, `use_doorkeeper`), or whose path is
  computed, is listed at its line without a path. A filter that is computed leaves `middlewareComplete` false.
- Active Record: a scope or a class method of the project that narrows a query, a join, and the columns assigned before
  `save` are not read: the statement's `builtText` is then true. A call on a value whose class is not known has no table.
- Active Record: a call that loads, saves or destroys a record runs what its class declares for that, and those above it and
  their concerns: callbacks, validations and `dependent:`. They are callees of the functions `load callbacks`, `save callbacks`
  and so on of the model, which the call runs. Where a gem's module or class method may add some, that function calls it by its
  name (`Paper::Trail.callbacks`), and lists behind it are incomplete. On a record whose class is not known the call itself is
  the gap. Associated records that are saved along with their owner are not followed.
- Ruby: a module that a method of the program mixes into a class under a name it puts together (`const_get`) is an ancestor of the
  class, where the parts of the name are written in the program. Where they are not, the class's methods that a module of
  the program no class mixes in by name also has may be another: a call of one names the method of the class, with a gap beside it.
- Ruby: a module that a program makes for a class and fills while it runs (`Module.new`, `define_method`) is not read. The methods
  whose names the class hands to the method that defines them (`request_cache :total`) have such a gap too; what is defined there under a
  name made of one (`find_by_token`) is not told.
- Ruby: a gem's module that a class includes is known by name only. A method that the program itself defines further up is
  taken to be the one called, though the module could have one of the same name.
- Active Record: `scope :shown, -> { … }` is a class method `shown` of the model, with the block as its body; one that a concern states is found in
  the concern's `ClassMethods`. Where the block isn't written there (`scope :shown, Filter`), a call of the scope is a gap.
- Ruby: a call on `self` in an application runs what the program's own classes have. Below a folder with a `*.gemspec` code that
  isn't in the program may derive from the class, and the call has a gap that says so. So has a call of a
  method that a class made while the program runs replaces: `Class.new(base) { def step … }` opens the calls of `step`, on `Base`, or below a
  value on each class that the program hands around. What such a class defines is read where it is made; its later use in other methods isn't.
  Where its block isn't written there (`Class.new(base, &block)`), every call on self in these classes has the gap.
  A class written in a text that is run (`eval`) is not seen.
- declarative_policy: the rules of a policy are functions of its class, `enables read_item`, `prevents read_item` and
  `ability read_item`, which ask the conditions. Which policy a check like `can?(user, :read_item, item)` asks is not
  stated at the check: look for the functions by the ability's name.
- Elasticsearch: a bulk request and a multi-search name their indices in the body. Such a call is a store call whose
  `storeOpen` says so; it has no `storeTouches`, and neither has a function of the project that sends one.
- Java: the class files of the libraries that `pom.xml`, `gradle.lockfile` and Gradle's version catalogs name are read for their
  classes, methods and types, not for what their code does. A version that only a Gradle script works out is not found, nor is a
  library that no build on this machine has fetched ([manual](manual.md#libraries)); the run names each. From such a library a type is known by name only. A static method that the file
  imports by its full name, and a call of SLF4J's `Logger`, are named by that; which overload it is stays open. Any other call
  into a library, of Log4j or Commons Logging too, is a call whose callee is not found, with no effect stated.
- Java, stored data: a repository of Spring Data has for each query method the statement of its `@Query`, or the one that Spring derives
  from its name; a property of an object that the class holds is left out of that. The text given to `EntityManager.createQuery` names
  classes and not tables, so its collection has the class's name where the class is kept in a table of another one.
- TypeScript: an exported value whose type only the compiler infers (`export const handler = make({ use: [auth] })`) has no
  type where another module uses it. A call through such a value, or through `any`, has no callee. The callers of the
  functions of its name have a gap that names its line.
- Solidity: a function kept in a member of a struct (`hooks.before = one`) is not followed to the call.
- Python and Ruby: a function kept in a dictionary or a hash (`store["take"](id)`, `store[:take].call(id)`) is not followed
  to the call.
- Code chosen at run time (reflection, `eval`, a name built from input) ends in a gap.

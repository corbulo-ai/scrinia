# Languages and frameworks

| Language | Needs on the machine |
|---|---|
| Go | nothing |
| TypeScript, JavaScript | nothing |
| Rust | nothing |
| Solidity | nothing |
| Python | Python 3.10 to 3.13 |
| Java | a JDK 21 |
| Ruby | Ruby 3.4 |
| C, C++ | clang 14 with its development headers (Debian and Ubuntu: `clang-14 llvm-14-dev libclang-14-dev`; macOS: `brew install llvm@14`) |

The program is used to parse and resolve the code. The code itself is never run, and nothing is built or installed.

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
| HTTP, Python | Flask, FastAPI, Django |
| HTTP, Rust and Ruby | axum, actix-web, Sinatra (modular applications) |
| Jobs and messages | Celery, RQ, Dramatiq, Huey, APScheduler, asynq, cron, BullMQ, Kafka, NATS, Pub/Sub, Temporal |
| Databases | database/sql, pgx, Redis, Python DB-API, sqlx, diesel, rusqlite, libpqxx, JavaScript SQL drivers and ORMs |
| Commands and settings | cobra, urfave/cli, pflag, viper, godotenv |
| Contracts | OpenZeppelin, Foundry, Hardhat, Anchor, Cosmos SDK |

A library with no rule is not an error: a call into it is in the graph with its name, and what it does is a gap.

## Known limits

- Routes of Spring, JAX-RS, Micronaut, Rails, classic Sinatra, Grape, Roda, Hanami, Hono, hapi, restify, polka, Elysia,
  aiohttp, Tornado, Bottle, Falcon, Sanic, Litestar, Pyramid, Starlette, Beego, Iris, go-restful, fasthttp/router, Rocket,
  warp and poem are not read. A list of routes is then not complete, and names the files to read.
- Tables declared in code and not in SQL, as in a Rails `schema.rb` or a Django model, are not read as stored data.
  `storeFields` and `collections` are then empty and still say `complete: true`: do not take that for "no tables".
- Django routes to class-based views (`View.as_view()`) are listed without their handler, so what a request reaches is not
  followed there.
- Calls that start a process are not marked as such in Python; an answer about them says so.
- Java, without the sources of its dependencies: a type from a library is known by name only.
- Code chosen at run time (reflection, `eval`, a name built from input) ends in a gap.

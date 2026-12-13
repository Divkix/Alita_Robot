// A Bridge is one process of internal/tearbridge: the repository's real Go code,
// against the PostgreSQL and Redis the models point it at. Requests overlap, as
// a bot's handlers do; each runs in its own goroutine. The binary is built with
// the race detector and halts on the first data race, which fails the step as
// assert:data-race.
import { spawn, type ChildProcess } from "node:child_process";
import { fileURLToPath } from "node:url";
import { fail, TestFailure } from "@anomaly/tear/mbt";

const MARKER = "\x1etear ";
const binDir = fileURLToPath(new URL("../.bin/", import.meta.url));
const repoRoot = fileURLToPath(new URL("../../", import.meta.url));

type Pending = { op: string; resolve: (v: unknown) => void; reject: (e: unknown) => void };

/** The failure a step reports, as a TestFailure tear can name. */
function failure(name: string, message: string): TestFailure {
  try {
    fail(name, message);
  } catch (e) {
    return e as TestFailure;
  }
}

export class Bridge {
  private readonly child: ChildProcess;
  private readonly pending = new Map<number, Pending>();
  private readonly stderr: string[] = [];
  private nextId = 1;
  private dead: TestFailure | undefined;
  readonly ready: Promise<unknown>;

  constructor(readonly name: string) {
    this.child = spawn(process.env.TEAR_BRIDGE_BIN ?? binDir + "tearbridge.test", [], {
      cwd: binDir,
      stdio: ["pipe", "pipe", "pipe"],
      env: {
        ...process.env,
        TEAR_BRIDGE: "1",
        ALITA_TEST_DATABASE: "true",
        DATABASE_URL:
          process.env.TEAR_DATABASE_URL ?? "postgres://postgres:postgres@localhost:5432/alita_tear?sslmode=disable",
        REDIS_ADDRESS: process.env.TEAR_REDIS_ADDRESS ?? "localhost:6379",
        REDIS_DB: process.env.TEAR_REDIS_DB ?? "13",
        BOT_TOKEN: "test-token",
        OWNER_ID: "1",
        MESSAGE_DUMP: "1",
        AUTO_MIGRATE: "true",
        MIGRATIONS_PATH: repoRoot + "migrations",
        GORACE: "halt_on_error=1 exitcode=66",
      },
    });
    let ready!: (v: unknown) => void;
    this.ready = new Promise((resolve) => (ready = resolve));
    this.pending.set(0, { op: "start", resolve: ready, reject: () => {} });

    let out = "";
    this.child.stdout!.setEncoding("utf8").on("data", (chunk: string) => {
      out += chunk;
      let nl: number;
      while ((nl = out.indexOf("\n")) >= 0) {
        const line = out.slice(0, nl);
        out = out.slice(nl + 1);
        if (line.startsWith(MARKER)) this.onReply(JSON.parse(line.slice(MARKER.length)));
        else this.log(line);
      }
    });
    let err = "";
    this.child.stderr!.setEncoding("utf8").on("data", (chunk: string) => {
      err += chunk;
      const lines = err.split("\n");
      err = lines.pop()!;
      for (const line of lines) this.log(line);
    });
    this.child.on("exit", (code, signal) => this.onExit(code, signal));
  }

  private log(line: string) {
    this.stderr.push(line);
    if (this.stderr.length > 400) this.stderr.splice(0, this.stderr.length - 400);
  }

  private onReply(r: { id: number; result?: unknown; error?: string; panic?: string }) {
    const p = this.pending.get(r.id);
    if (!p) return;
    this.pending.delete(r.id);
    if (r.panic !== undefined) p.reject(failure("go-panic", `${p.op} panicked: ${r.panic}`));
    else p.resolve({ result: r.result, error: r.error });
  }

  private onExit(code: number | null, signal: string | null) {
    const log = this.stderr.join("\n");
    const race = log.indexOf("WARNING: DATA RACE");
    this.dead =
      race >= 0
        ? failure("data-race", `bridge ${this.name}: ${log.slice(race, race + 6000)}`)
        : failure("bridge-exit", `bridge ${this.name} exited (${code ?? signal}):\n${log.slice(-4000)}`);
    for (const p of this.pending.values()) p.reject(this.dead);
    this.pending.clear();
    if (bridges.get(this.name) === this) bridges.delete(this.name);
  }

  /** Runs op; resolves with its result or its error, as data. */
  async call<T = unknown>(op: string, args?: unknown): Promise<{ result: T; error?: string }> {
    if (this.dead) throw this.dead;
    await this.ready;
    const id = this.nextId++;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { op, resolve: resolve as (v: unknown) => void, reject });
      this.child.stdin!.write(JSON.stringify({ id, op, args: args ?? {} }) + "\n");
    });
  }

  /** Runs op and fails the step as unexpected-error:<op> when it returns an error. */
  async must<T = unknown>(op: string, args?: unknown): Promise<T> {
    const r = await this.call<T>(op, args);
    if (r.error !== undefined) throw failure(`unexpected-error:${op}`, r.error);
    return r.result;
  }
}

const bridges = new Map<string, Bridge>();

/** The bridge process for a replica, started on first use and again after it exits. */
export function bridge(name = "a"): Bridge {
  let b = bridges.get(name);
  if (!b) {
    b = new Bridge(name);
    bridges.set(name, b);
  }
  return b;
}

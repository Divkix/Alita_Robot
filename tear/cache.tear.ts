// The read-through cache (alita/db/cache) in front of a one-table repository whose
// write commits the row and then calls DeleteCache, as every alita/db package does.
// The bridge can stop an action at one of its Redis commands, so the model chooses
// how a write and a read interleave, and each interleaving replays from its token.
import { assert, choice, expect, host, test, type Choice } from "@anomaly/tear/mbt";
import { bridge, type Bridge } from "./lib/bridge.ts";

const KEY = "k";

type Act =
  | { op: "write"; hold: "" | "del" } // "del": stop the write before its Redis DEL
  | { op: "read"; hold: "" | "get" | "set" } // stop the read before its Redis GET, or its load before its SET
  | { op: "release"; label: string }
  | { op: "redis"; down: boolean }
  | { op: "tick" }; // a tick of the job that retries the deletes Redis missed

interface Snap {
  held: string[];
  down: boolean;
  redis: Record<string, string | null>;
  truth: Record<string, string>;
}

interface App {
  b: Bridge;
  ns: string;
  bug?: string;
  writes: number;
}

const kv = host<App, Act, unknown, Snap>({
  async open(ctx) {
    const b = bridge();
    const { ns } = await b.must<{ ns: string }>("open");
    return { b, ns, bug: ctx.bug, writes: 0 };
  },
  act(app, a) {
    const key = { ns: app.ns, key: KEY };
    switch (a.op) {
      case "write":
        return app.b.must("kv.write", { ...key, value: `v${++app.writes}`, hold: a.hold, bug: app.bug ?? "" });
      case "read":
        return app.b.must("kv.read", { ...key, hold: a.hold });
      case "release":
        return app.b.must("release", { label: a.label });
      case "redis":
        return app.b.must("redis.down", { down: a.down });
      case "tick":
        return app.b.must("job.tick", { name: "cachePendingDeletes" });
    }
  },
  observe: (app) => app.b.must<Snap>("kv.observe", { ns: app.ns, keys: [KEY] }),
  async close(app) {
    await app.b.must("release");
    await app.b.must("redis.down", { down: false });
  },
});

const writeHeld = (s: Snap) => s.held.some((l) => l.startsWith("write"));
const readHeld = (s: Snap) => s.held.some((l) => l.startsWith("read"));

function checkReply(s: Snap, a: Act, reply: unknown) {
  // A read that overlaps no write must return what the table holds.
  if (a.op === "read" && typeof reply === "string" && !writeHeld(s)) {
    expect(reply, "read-sees-last-write").toEqual(s.truth[KEY]);
  }
  if (a.op === "release") {
    for (const r of reply as { op: string; error?: string; expired?: boolean }[]) {
      assert(!r.expired, "hold-expired", `${r.op} waited at its gate past its context deadline`);
      assert(r.error === undefined, "released-op-failed", `${r.op}: ${r.error}`);
    }
  }
}

function checkRedis(s: Snap, missed = false) {
  // Until a write's DEL has run, Redis may still hold the value before it.
  if (writeHeld(s) || s.down || missed) return;
  const r = s.redis[KEY];
  assert(
    r === null || r === s.truth[KEY],
    "redis-agrees",
    `Redis holds ${JSON.stringify(r)} while the table holds ${JSON.stringify(s.truth[KEY])}`,
  );
}

export default test<Act, undefined, { kv: typeof kv }>({
  id: "cache-interleavings",
  description: "A read that starts after a write returned sees that write, however the two overlapped before",
  maxSteps: 12,
  bug: "write-skips-invalidate",
  hosts: { kv },
  choices(w): Choice<Act>[] {
    const s = w.snapshots.kv;
    const out: Choice<Act>[] = [choice<Act>({ op: "write", hold: "" })];
    if (!writeHeld(s)) out.push(choice<Act>({ op: "write", hold: "del" }));
    // A read never starts while another is held: it would join the held load and wait.
    if (!readHeld(s)) {
      out.push(
        choice<Act>({ op: "read", hold: "" }, 2),
        choice<Act>({ op: "read", hold: "get" }),
        choice<Act>({ op: "read", hold: "set" }),
      );
    }
    for (const label of s.held) out.push(choice<Act>({ op: "release", label }, 2));
    return out;
  },
  act(w, a) {
    w.hosts.kv.send(a);
  },
  reply(w, sent, reply) {
    checkReply(w.snapshots.kv, sent.action, reply);
  },
  check(w) {
    checkRedis(w.snapshots.kv);
  },
});

interface Outage {
  missed: boolean; // a write's DEL failed in an outage and nothing has deleted the old value since
}

export const outage = test<Act, Outage, { kv: typeof kv }>({
  id: "cache-outage",
  description: "A write made while Redis is down is not served stale once Redis is back",
  maxSteps: 10,
  hosts: { kv },
  state: () => ({ missed: false }),
  choices(w): Choice<Act>[] {
    return [
      choice<Act>({ op: "write", hold: "" }),
      choice<Act>({ op: "read", hold: "" }, 2),
      choice<Act>({ op: "redis", down: !w.snapshots.kv.down }),
      choice<Act>({ op: "tick" }),
    ];
  },
  act(w, a) {
    // A write's DEL fails while Redis is down, and Redis keeps the old value
    // until a later write's DEL or a retry tick reaches it. Reads never see it.
    if (a.op === "write" || a.op === "tick") {
      w.state.missed = w.snapshots.kv.down && (w.state.missed || a.op === "write");
    }
    w.hosts.kv.send(a);
  },
  reply(w, sent, reply) {
    checkReply(w.snapshots.kv, sent.action, reply);
  },
  check(w) {
    checkRedis(w.snapshots.kv, w.state.missed);
  },
});

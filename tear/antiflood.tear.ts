// /setflood on two replicas of the bot, each a bridge process with its own
// in-process cache layer over the shared PostgreSQL and Redis. A setter that
// reports success must leave its value in the table.
import { assert, choice, expect, host, test, type Choice } from "@anomaly/tear/mbt";
import { bridge, type Bridge } from "./lib/bridge.ts";

type Replica = "a" | "b";
type Act = { op: "set"; replica: Replica; limit: number } | { op: "get"; replica: Replica };

interface Snap {
  limit: number | null; // the table's flood_limit; null when the chat has no row
}

interface App {
  replicas: Record<Replica, Bridge>;
  chat: number;
}

const flood = host<App, Act, unknown, Snap>({
  async open() {
    const replicas = { a: bridge("a"), b: bridge("b") };
    const { chat } = await replicas.a.must<{ chat: number }>("open");
    await replicas.b.ready;
    return { replicas, chat };
  },
  act(app, a) {
    const r = app.replicas[a.replica];
    return a.op === "set" ? r.must("flood.set", { chat: app.chat, int: a.limit }) : r.must("flood.get", { chat: app.chat });
  },
  observe: (app) => app.replicas.a.must<Snap>("flood.observe", { chat: app.chat }),
});

export default test<Act, undefined, { flood: typeof flood }>({
  id: "antiflood-replicas",
  description: "A flood limit a replica reports as saved is the limit the table holds",
  maxSteps: 8,
  hosts: { flood },
  choices(): Choice<Act>[] {
    const out: Choice<Act>[] = [];
    for (const replica of ["a", "b"] as const) {
      out.push(choice<Act>({ op: "get", replica }));
      for (const limit of [0, 5]) out.push(choice<Act>({ op: "set", replica, limit }));
    }
    return out;
  },
  act(w, a) {
    w.hosts.flood.send(a);
  },
  reply(w, sent, reply) {
    if (sent.action.op !== "set") return;
    const r = reply as { err?: string };
    assert(r.err === undefined, "set-failed", r.err);
    // No row reads as the default, limit 0.
    expect(w.snapshots.flood.limit ?? 0, "saved-limit-is-stored").toEqual(sent.action.limit);
  },
});

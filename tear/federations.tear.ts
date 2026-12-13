// /subfed, /unsubfed, /fban and /unfban on one federation, with up to three
// admins' commands handled at once, as the bot's concurrent handlers do.
import { assert, choice, host, test, type Choice } from "@anomaly/tear/mbt";
import { bridge, type Bridge } from "./lib/bridge.ts";

const TARGETS = [1, 2, 3, 4, 5, 6]; // indexes of the federations it may subscribe to
const BANNED = 7; // index of the user it may fban
const CAP = 5; // federations.MaxSubscriptions

type Act = { op: "sub" | "unsub"; target: number } | { op: "fban" | "unfban"; user: number };

interface Snap {
  subs: number;
  subscribed: number[];
  banned: number[];
}

interface State {
  step: number;
  created: number[]; // users whose fban reported a new ban in this step
}

interface App {
  b: Bridge;
  feds: string[]; // feds[0] is the federation under test
  users: number[];
}

const fed = host<App, Act, unknown, Snap>({
  async open() {
    const b = bridge();
    const { users } = await b.must<{ users: number[] }>("open");
    const feds = await b.must<string[]>("fed.setup", { users: users.slice(0, TARGETS.length + 1) });
    return { b, feds, users };
  },
  act(app, a) {
    const f = app.feds[0];
    switch (a.op) {
      case "sub":
        return app.b.must("fed.subscribe", { fed: f, str: app.feds[a.target] });
      case "unsub":
        return app.b.must("fed.unsubscribe", { fed: f, str: app.feds[a.target] });
      case "fban":
        return app.b.must("fed.fban", { fed: f, user: app.users[a.user], users: app.users });
      case "unfban":
        return app.b.must("fed.unfban", { fed: f, user: app.users[a.user] });
    }
  },
  observe: (app) => app.b.must<Snap>("fed.observe", { fed: app.feds[0], feds: app.feds, users: app.users }),
});

// Errors a command reports to its admin by design.
const expected: Record<Act["op"], string[]> = {
  sub: ["subscription limit reached", "already subscribed"],
  unsub: ["record not found"],
  fban: [],
  unfban: ["record not found"],
};

export default test<Act, State, { fed: typeof fed }>({
  id: "federation-subscriptions",
  description: "A federation never passes its subscription cap, and one fban is reported as new once",
  maxSteps: 10,
  concurrency: 3,
  hosts: { fed },
  state: () => ({ step: 0, created: [] }),
  choices(w): Choice<Act>[] {
    const s = w.snapshots.fed;
    const out: Choice<Act>[] = TARGETS.map((target) =>
      s.subscribed.includes(target) ? choice<Act>({ op: "unsub", target }) : choice<Act>({ op: "sub", target }, 3),
    );
    out.push(choice<Act>({ op: s.banned.includes(BANNED) ? "unfban" : "fban", user: BANNED }));
    return out;
  },
  act(w, a) {
    w.hosts.fed.send(a);
  },
  reply(w, sent, reply) {
    const a = sent.action;
    const r = reply as { err?: string; created?: boolean };
    assert(r.err === undefined || expected[a.op].includes(r.err), "unexpected-error", `${a.op}: ${r.err}`);
    if (a.op === "fban" && r.created) {
      if (w.state.step !== sent.step) w.state = { step: sent.step, created: [] };
      assert(!w.state.created.includes(a.user), "fban-created-once", "two fbans of one user in one step both reported a new ban");
      w.state.created.push(a.user);
    }
  },
  check(w) {
    const n = w.snapshots.fed.subs;
    assert(n <= CAP, "subscription-cap", `the federation has ${n} subscriptions; the cap is ${CAP}`);
  },
});

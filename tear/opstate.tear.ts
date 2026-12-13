// The join claim (opstate.ClaimAt) and the leave fence (opstate.FenceAt) for one
// member, through Redis outages. Telegram sends each join as several copies; the
// first copy of a new membership must win the claim and every other copy lose.
// Dates only grow, so each join or leave is later than everything before it.
import { choice, expect, host, test, type Choice } from "@anomaly/tear/mbt";
import { bridge, type Bridge } from "./lib/bridge.ts";

type Act =
  | { op: "join"; at: number } // the first copy of a join
  | { op: "copy"; at: number } // another copy of the last join
  | { op: "leave"; at: number }
  | { op: "redis"; down: boolean };

interface Snap {
  down: boolean;
}

interface State {
  lastJoin: number; // date of the last join, 0 before any
  claimed: boolean; // a join claimed the member since the last leave
}

interface App {
  b: Bridge;
  ns: string;
}

const claims = host<App, Act, unknown, Snap>({
  async open() {
    const b = bridge();
    const { ns } = await b.must<{ ns: string }>("open");
    return { b, ns };
  },
  act(app, a) {
    switch (a.op) {
      case "join":
      case "copy":
        return app.b.must("op.claim", { str: app.ns, int: a.at });
      case "leave":
        return app.b.must("op.fence", { str: app.ns, int: a.at });
      case "redis":
        return app.b.must("redis.down", { down: a.down });
    }
  },
  observe: (app) => app.b.must<Snap>("op.observe"),
  async close(app) {
    await app.b.must("redis.down", { down: false });
  },
});

export default test<Act, State, { claims: typeof claims }>({
  id: "join-claims",
  description: "Each membership's first join copy wins its claim, through Redis outages",
  maxSteps: 10,
  hosts: { claims },
  state: () => ({ lastJoin: 0, claimed: false }),
  choices(w): Choice<Act>[] {
    const at = (w.step + 1) * 10;
    const out: Choice<Act>[] = [choice<Act>({ op: "join", at }, 2), choice<Act>({ op: "leave", at })];
    if (w.state.lastJoin > 0) out.push(choice<Act>({ op: "copy", at: w.state.lastJoin }));
    out.push(choice<Act>({ op: "redis", down: !w.snapshots.claims.down }));
    return out;
  },
  act(w, a) {
    if (a.op === "join") w.state.lastJoin = a.at;
    w.hosts.claims.send(a);
  },
  reply(w, sent, reply) {
    const a = sent.action;
    if (a.op === "join") {
      expect(reply !== "lost", "new-membership-wins").toEqual(!w.state.claimed);
      w.state.claimed = true;
    }
    if (a.op === "copy") expect(reply, "copy-loses").toEqual("lost");
    if (a.op === "leave") w.state.claimed = false;
  },
});

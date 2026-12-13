// /warn, /rmwarn, /resetwarns, /warns and /resetallwarns on one chat, through
// the warns repository. The handlers trust two answers: whether a reset removed
// warns, and whether anyone in the chat is warned at all.
import { assert, choice, expect, host, test, type Choice } from "@anomaly/tear/mbt";
import { bridge, type Bridge } from "./lib/bridge.ts";

type UserOp = "warn" | "remove" | "reset" | "get";
type Act = { op: UserOp; user: number } | { op: "resetAll" };

interface Snap {
  rows: (number | null)[]; // num_warns by user; null when the user has no row
  chatWarns: number; // GetAllChatWarns: /resetallwarns asks to confirm only when it is not 0
  listed: number; // users ListChatWarns returns, the chat's warned users
}

interface State {
  hadWarns: boolean; // whether the user a reset names had warns before it
}

interface App {
  b: Bridge;
  chat: number;
  users: number[];
}

const USERS = [0, 1];

const warnsHost = host<App, Act, unknown, Snap>({
  async open() {
    const b = bridge();
    const { chat, users } = await b.must<{ chat: number; users: number[] }>("open");
    return { b, chat, users: users.slice(0, USERS.length) };
  },
  act(app, a) {
    const base = { chat: app.chat, users: app.users };
    if (a.op === "resetAll") return app.b.must("warns.resetAll", base);
    return app.b.must(`warns.${a.op}`, { ...base, user: app.users[a.user] });
  },
  observe: (app) => app.b.must<Snap>("warns.observe", { chat: app.chat, users: app.users }),
});

export default test<Act, State, { warns: typeof warnsHost }>({
  id: "warns",
  description: "Reset and reset-all agree with who is warned",
  maxSteps: 10,
  hosts: { warns: warnsHost },
  state: () => ({ hadWarns: false }),
  choices(): Choice<Act>[] {
    const out: Choice<Act>[] = [choice<Act>({ op: "resetAll" })];
    for (const user of USERS) {
      out.push(choice<Act>({ op: "warn", user }, 2));
      for (const op of ["remove", "reset", "get"] as const) out.push(choice<Act>({ op, user }));
    }
    return out;
  },
  act(w, a) {
    if (a.op === "reset") w.state.hadWarns = (w.snapshots.warns.rows[a.user] ?? 0) > 0;
    w.hosts.warns.send(a);
  },
  reply(w, sent, reply) {
    const r = reply as { err?: string; reset?: boolean };
    assert(r.err === undefined, "warns-op-failed", `${sent.action.op}: ${r.err}`);
    if (sent.action.op === "reset") expect(r.reset, "reset-reports-warns").toEqual(w.state.hadWarns);
  },
  check(w) {
    const s = w.snapshots.warns;
    expect(s.chatWarns, "warned-user-count").toEqual(s.listed);
  },
});

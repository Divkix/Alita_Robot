// Two admins change a new chat's settings at the same moment. Each setter's first
// write creates the chat's settings row, so both handlers may try to create it.
import { assert, choice, host, test, type Choice } from "@anomaly/tear/mbt";
import { bridge, type Bridge } from "./lib/bridge.ts";

type Toggle = "notes.private" | "disable.del" | "reports.status";
type Act = { op: Toggle; on: boolean } | { op: "reports.block"; user: number };

interface App {
  b: Bridge;
  chat: number;
  users: number[];
}

const settings = host<App, Act, unknown, null>({
  async open() {
    const b = bridge();
    const { chat, users } = await b.must<{ chat: number; users: number[] }>("open");
    return { b, chat, users };
  },
  act(app, a) {
    if (a.op === "reports.block") return app.b.must(a.op, { chat: app.chat, user: app.users[a.user] });
    return app.b.must(a.op, { chat: app.chat, bool: a.on });
  },
});

export default test<Act, undefined, { settings: typeof settings }>({
  id: "first-settings-write",
  description: "Every settings command an admin sends is saved, also when another arrives at once",
  maxSteps: 4,
  concurrency: 2,
  hosts: { settings },
  choices(): Choice<Act>[] {
    const out: Choice<Act>[] = [];
    for (const op of ["notes.private", "disable.del", "reports.status"] as const) {
      for (const on of [true, false]) out.push(choice<Act>({ op, on }));
    }
    for (const user of [1, 2]) out.push(choice<Act>({ op: "reports.block", user }));
    return out;
  },
  act(w, a) {
    w.hosts.settings.send(a);
  },
  reply(_w, sent, reply) {
    const r = reply as { err?: string };
    assert(r.err === undefined, "setting-saved", `${sent.action.op}: ${r.err}`);
  },
});

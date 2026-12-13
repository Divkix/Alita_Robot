// /addblacklist, a panel bulk import and /blaction on one chat. /blaction stores
// the action in every word's row, and a new word copies it from the oldest row.
// An add can stop just before its INSERT, so the model chooses what runs between
// an add reading the chat's words and writing its own. A write that waits for the
// stopped add replies that it is blocked, and the release reports its result.
import { assert, choice, host, test, type Choice } from "@anomaly/tear/mbt";
import { bridge, type Bridge } from "./lib/bridge.ts";

const WORDS = ["w1", "w2", "w3", "w4"];
const BULKS = [
  ["w1", "w2"],
  ["w3", "w4"],
];

type Hold = "" | "insert";
type Act =
  | { op: "add"; word: string; hold: Hold }
  | { op: "bulk"; words: string[]; hold: Hold }
  | { op: "action"; action: string }
  | { op: "release"; label: string };

interface Snap {
  rows: { word: string; action: string }[];
  held: string[];
}

interface App {
  b: Bridge;
  chat: number;
}

const bl = host<App, Act, unknown, Snap>({
  async open() {
    const b = bridge();
    const { chat } = await b.must<{ chat: number }>("open");
    return { b, chat };
  },
  act(app, a) {
    switch (a.op) {
      case "add":
        return app.b.must("bl.add", { chat: app.chat, str: a.word, hold: a.hold });
      case "bulk":
        return app.b.must("bl.bulk", { chat: app.chat, strs: a.words, hold: a.hold });
      case "action":
        return app.b.must("bl.action", { chat: app.chat, str: a.action });
      case "release":
        return app.b.must("release", { label: a.label });
    }
  },
  observe: (app) => app.b.must<Snap>("bl.observe", { chat: app.chat }),
  async close(app) {
    await app.b.must("release");
  },
});

// By design an add of a word the chat has fails on the unique index, and an action
// needs a word to store it on; a bulk add skips the words the chat has.
function checkOutcome(op: string, r: { err?: string }) {
  if (op.startsWith("add") && r.err?.includes("duplicate key")) return;
  if (op.startsWith("action") && r.err === "chat has no blacklisted words") return;
  assert(r.err === undefined, `${op.split(" ")[0]}-failed`, `${op}: ${r.err}`);
}

export default test<Act, undefined, { bl: typeof bl }>({
  id: "blacklist-action",
  description: "Every word of a chat punishes with the chat's one action, and a bulk add stores its new words",
  maxSteps: 10,
  hosts: { bl },
  choices(w): Choice<Act>[] {
    const s = w.snapshots.bl;
    // One held operation at a time; the list otherwise stays the same, which keeps shrinking simple.
    const holds: Hold[] = s.held.length > 0 ? [""] : ["", "insert"];
    const out: Choice<Act>[] = [];
    for (const hold of holds) {
      for (const word of WORDS) out.push(choice<Act>({ op: "add", word, hold }, 2));
      for (const words of BULKS) out.push(choice<Act>({ op: "bulk", words, hold }));
    }
    for (const action of ["ban", "mute", "warn"]) out.push(choice<Act>({ op: "action", action }));
    for (const label of s.held) out.push(choice<Act>({ op: "release", label }, 2));
    return out;
  },
  act(w, a) {
    w.hosts.bl.send(a);
  },
  reply(_w, sent, reply) {
    const a = sent.action;
    if (a.op === "release") {
      for (const r of reply as { op: string; result: { err?: string }; expired?: boolean }[]) {
        assert(!r.expired, "hold-expired", `${r.op} waited at its gate past its context deadline`);
        checkOutcome(r.op, r.result);
      }
    } else if (!(reply as { held?: boolean }).held) {
      checkOutcome(a.op, reply as { err?: string });
    }
  },
  check(w) {
    const actions = new Set(w.snapshots.bl.rows.map((r) => r.action));
    assert(actions.size <= 1, "one-action", `the chat's words punish with ${[...actions].join(" and ")}`);
  },
});

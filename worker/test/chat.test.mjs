// End-to-end chat tests against a local `wrangler dev` and a mock 42 API: node --test worker/test/
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtempSync, readdirSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { DatabaseSync } from "node:sqlite";
import { after, before, describe, test } from "node:test";
import { setTimeout as sleep } from "node:timers/promises";

import { APP_UID, startMock42 } from "./mock42.mjs";

const ADMIN = "local-admin";

function freePort() {
  return new Promise((resolve) => {
    const s = createServer().listen(0, "127.0.0.1", () => {
      const { port } = s.address();
      s.close(() => resolve(port));
    });
  });
}

async function startWorker(apiPort, extraVars = []) {
  const port = await freePort();
  const state = mkdtempSync(join(tmpdir(), "42chat-"));
  const vars = [`FT_API_BASE:http://127.0.0.1:${apiPort}`, `FT_CLIENT_ID:${APP_UID}`, `CHAT_ADMIN_TOKEN:${ADMIN}`, ...extraVars];
  const child = spawn(
    "npx",
    ["--yes", "wrangler", "dev", "--ip", "127.0.0.1", "--port", String(port), "--inspector-port", String(await freePort()), "--persist-to", state, ...vars.flatMap((v) => ["--var", v])],
    { cwd: new URL("..", import.meta.url), detached: true, stdio: ["ignore", "pipe", "pipe"], env: { ...process.env, CI: "1", WRANGLER_SEND_METRICS: "false" } },
  );
  let log = "";
  child.stdout.on("data", (d) => (log += d));
  child.stderr.on("data", (d) => (log += d));
  const stop = async () => {
    const exited = child.exitCode !== null ? null : new Promise((r) => child.once("exit", r));
    try { process.kill(-child.pid, "SIGTERM"); } catch {}
    await exited;
    rmSync(state, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
  };
  for (let i = 0; i < 200; i++) {
    try {
      if ((await fetch(`http://127.0.0.1:${port}/health`)).ok) return { port, stop, state };
    } catch {}
    await sleep(150);
  }
  await stop();
  throw new Error(`wrangler dev did not start:\n${log}`);
}

function connect(port, token) {
  const ws = new WebSocket(`ws://127.0.0.1:${port}/chat/campus`, { headers: { Authorization: `Bearer ${token}` } });
  const queue = [];
  let wake = () => {};
  ws.onmessage = (e) => { queue.push(JSON.parse(e.data)); wake(); };
  const closed = new Promise((r) => { ws.onclose = (e) => { r(e.code); wake(); }; });
  ws.onerror = () => {};
  return {
    ws, closed, queue,
    send: (o) => ws.send(typeof o === "string" ? o : JSON.stringify(o)),
    async next(type) {
      const deadline = Date.now() + 5000;
      for (;;) {
        const i = queue.findIndex((m) => m.type === type);
        if (i >= 0) return queue.splice(i, 1)[0];
        const left = deadline - Date.now();
        if (left <= 0) throw new Error(`no "${type}" event; queued: ${JSON.stringify(queue)}`);
        await Promise.race([new Promise((r) => (wake = r)), sleep(left, undefined, { ref: false })]);
      }
    },
  };
}

const upgradeStatus = async (port, token) => {
  const { request } = await import("node:http");
  return new Promise((resolve, reject) => {
    const req = request({ host: "127.0.0.1", port, path: "/chat/campus", headers: {
      Connection: "Upgrade", Upgrade: "websocket", "Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ==",
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    } });
    req.on("response", async (res) => { let b = ""; for await (const c of res) b += c; resolve([res.statusCode, JSON.parse(b).error]); });
    req.on("upgrade", (_, s) => { s.destroy(); resolve([101]); });
    req.on("error", reject);
    req.end();
  });
};

let api, main, short, off;
before(async () => {
  api = await startMock42();
  const apiPort = api.address().port;
  [main, short, off] = await Promise.all([startWorker(apiPort), startWorker(apiPort, ["CHAT_RETENTION_HOURS:0.0006", "CHAT_DM_RETENTION_HOURS:0.0012"]), startWorker(apiPort, ["CHAT_DISABLED:1"])]);
});
after(async () => {
  await Promise.all([main?.stop(), short?.stop(), off?.stop()]);
  api?.closeAllConnections();
  api?.close();
});

// Each test uses its own campus, so tests are independent and can run together.
describe("campus chat", { concurrency: true }, () => {
  test("rejects missing, invalid and foreign-app tokens", async () => {
    assert.deepEqual(await upgradeStatus(main.port), [401, "unauthorized"]);
    assert.deepEqual(await upgradeStatus(main.port, "garbage"), [401, "unauthorized"]);
    assert.deepEqual(await upgradeStatus(main.port, "eve:9:1:other-app"), [403, "wrong_app"]);
    assert.equal((await fetch(`http://127.0.0.1:${main.port}/chat/campus`)).status, 426);
  });

  test("can be switched off while moderation keeps working", async () => {
    assert.deepEqual(await upgradeStatus(off.port, "alice:1:130"), [503, "chat_disabled"]);
    const reports = await fetch(`http://127.0.0.1:${off.port}/chat/admin/reports?campus_id=130`, { headers: { Authorization: `Bearer ${ADMIN}` } });
    assert.deepEqual([reports.status, await reports.json()], [200, { reports: [] }]);
  });

  test("accepts logins with a hyphen and matches their mentions exactly", async () => {
    const a = connect(main.port, "ael-kha:1:140::minishell");
    assert.deepEqual((await a.next("welcome")).online, ["ael-kha"]);
    const b = connect(main.port, "bob:2:140::minishell");
    await b.next("welcome");
    for (const c of [a, b]) {
      c.send({ type: "join", room: "minishell" });
      await c.next("room");
    }
    const mentioned = async () => {
      const again = connect(main.port, "ael-kha:1:140::minishell");
      const { rooms } = await again.next("welcome");
      again.ws.close();
      return rooms[0].mentioned;
    };
    b.send({ type: "send", room: "minishell", body: "hi @ael-kha-2 and @ael" });
    await a.next("message");
    assert.equal(await mentioned(), false);
    b.send({ type: "send", room: "minishell", body: "hi @ael-kha" });
    await a.next("message");
    assert.equal(await mentioned(), true);
    a.send({ type: "dm", login: "bob", body: "hey" });
    assert.equal((await b.next("dm")).message.login, "ael-kha");
  });

  test("delivers within a campus only, tracks presence, strips escapes", async () => {
    const a = connect(main.port, "alice:1:10");
    const hello = await a.next("welcome");
    assert.equal(hello.campus, "Campus 10");
    assert.deepEqual(hello.online, ["alice"]);
    const other = connect(main.port, "zed:2:11");
    await other.next("welcome");
    const b = connect(main.port, "bob:3:10");
    assert.deepEqual((await b.next("welcome")).online, ["alice", "bob"]);
    assert.equal((await a.next("join")).login, "bob");

    b.send({ type: "send", body: "hi \u001b[31mred\u0007\u202e\nthere", login: "alice" });
    const { message } = await a.next("message");
    assert.equal(message.login, "bob");
    assert.equal(message.body, "hi [31mred there");
    await b.next("message");
    assert.equal(other.queue.length, 0);

    b.ws.close();
    assert.equal((await a.next("leave")).login, "bob");
    const again = connect(main.port, "bob:3:10");
    assert.equal((await again.next("welcome")).messages.length, 1);
  });

  test("validates and rate limits messages", async () => {
    const a = connect(main.port, "alice:1:20");
    await a.next("welcome");
    for (const [frame, code] of [["not json", "invalid_frame"], [{ type: "send", body: " \u0000 " }, "empty"], [{ type: "send", body: "x".repeat(501) }, "too_long"]]) {
      a.send(frame);
      assert.equal((await a.next("error")).code, code);
    }
    for (let i = 0; i < 6; i++) a.send({ type: "send", body: `m${i}` });
    assert.equal((await a.next("error")).code, "rate_limited");
    assert.equal(a.queue.filter((m) => m.type === "message").length, 5);
    for (let i = 0; i < 40; i++) a.send({ type: "nope" });
    assert.equal(await a.closed, 4029);
  });

  test("block hides past and new messages until unblock", async () => {
    const a = connect(main.port, "alice:1:30");
    const b = connect(main.port, "bob:3:30");
    await Promise.all([a.next("welcome"), b.next("welcome")]);
    b.send({ type: "send", body: "one" });
    await a.next("message");
    a.send({ type: "block", login: "BOB" });
    assert.deepEqual(await a.next("history"), { type: "history", messages: [], campus_read: 0, blocked: ["bob"], threads: [], rooms: [] });
    b.send({ type: "send", body: "two" });
    await b.next("message");
    await b.next("message");
    a.send({ type: "send", body: "marker" });
    assert.equal((await a.next("message")).message.body, "marker");
    a.send({ type: "unblock", login: "bob" });
    assert.deepEqual((await a.next("history")).messages.map((m) => m.body), ["one", "two", "marker"]);
    a.send({ type: "block", login: "ghost" });
    assert.equal((await a.next("error")).code, "unknown_user");
    a.send({ type: "block", login: "alice" });
    assert.equal((await a.next("error")).code, "self");
  });

  test("report, ban and unban", async () => {
    const admin = (path, body, token = ADMIN) => fetch(`http://127.0.0.1:${main.port}/chat/admin/${path}`, {
      method: body ? "POST" : "GET", headers: { Authorization: `Bearer ${token}` }, body: body && JSON.stringify(body),
    });
    const a = connect(main.port, "alice:1:40");
    const b = connect(main.port, "bob:3:40");
    await Promise.all([a.next("welcome"), b.next("welcome")]);
    b.send({ type: "send", body: "rude" });
    const { message } = await a.next("message");
    a.send({ type: "report", message_id: message.id });
    assert.equal((await a.next("ok")).action, "report");

    assert.equal((await admin("reports?campus_id=40", null, "wrong")).status, 401);
    const { reports } = await (await admin("reports?campus_id=40")).json();
    assert.equal(reports.length, 1);
    assert.equal(reports[0].body, "rude");
    assert.equal(reports[0].author_id, 3);

    assert.equal((await admin("ban", { campus_id: 40, user_id: 3 })).status, 400);
    assert.equal((await admin("ban", { campus_id: 40, user_id: 3, hours: 1 })).status, 200);
    assert.equal(await b.closed, 4003);
    assert.deepEqual((await a.next("history")).messages, []);
    assert.deepEqual(await upgradeStatus(main.port, "bob:3:40"), [403, "banned"]);
    await admin("unban", { campus_id: 40, user_id: 3 });
    assert.deepEqual(await upgradeStatus(main.port, "bob:3:40"), [101]);
  });

  test("keeps at most three sessions per user", async () => {
    const all = [];
    for (let i = 0; i < 4; i++) {
      all.push(connect(main.port, "alice:1:50"));
      await all[i].next("welcome");
    }
    // Check for the close frame itself; local workerd can hold the TCP socket open ~10s longer.
    for (let i = 0; i < 40 && all[0].ws.readyState === WebSocket.OPEN; i++) await sleep(25);
    assert.notEqual(all[0].ws.readyState, WebSocket.OPEN);
    assert.equal(all[3].ws.readyState, WebSocket.OPEN);
  });

  test("direct messages stay private, wait for offline members and track unread", async () => {
    const a = connect(main.port, "alice:1:70");
    const b = connect(main.port, "bob:3:70");
    const c = connect(main.port, "carol:4:70");
    await Promise.all([a, b, c].map((x) => x.next("welcome")));
    a.send({ type: "dm", login: "Bob", body: "psst" });
    const { message } = await b.next("dm");
    assert.deepEqual([message.login, message.to, message.body], ["alice", "bob", "psst"]);
    await a.next("dm");

    // Carol can neither read, open nor report it.
    c.send({ type: "report", message_id: message.id });
    assert.equal((await c.next("error")).code, "unknown_message");
    c.send({ type: "open", login: "bob" });
    assert.deepEqual(await c.next("thread"), { type: "thread", login: "bob", member: true, messages: [] });
    assert.equal(c.queue.some((m) => JSON.stringify(m).includes("psst")), false);
    const spy = connect(main.port, "carol:4:70");
    const seen = await spy.next("welcome");
    assert.deepEqual([seen.messages, seen.threads], [[], []]);

    // Offline delivery with an unread count, cleared by "read".
    b.ws.close();
    await a.next("leave");
    a.send({ type: "dm", login: "bob", body: "later" });
    await a.next("dm");
    const b2 = connect(main.port, "bob:3:70");
    const [thread] = (await b2.next("welcome")).threads;
    assert.deepEqual([thread.login, thread.unread], ["alice", 2]);
    b2.send({ type: "open", login: "alice" });
    const opened = await b2.next("thread");
    assert.deepEqual(opened.messages.map((m) => m.body), ["psst", "later"]);
    b2.send({ type: "read", login: "alice", message_id: 1e12 });
    assert.equal((await b2.next("read")).login, "alice");
    const b3 = connect(main.port, "bob:3:70");
    assert.equal((await b3.next("welcome")).threads[0].unread, 0);
    a.send({ type: "dm", login: "bob", body: "new" });
    await b3.next("dm");
    const b4 = connect(main.port, "bob:3:70");
    assert.equal((await b4.next("welcome")).threads[0].unread, 1);

    b3.send({ type: "report", message_id: message.id });
    await b3.next("ok");
    const res = await fetch(`http://127.0.0.1:${main.port}/chat/admin/reports?campus_id=70`, { headers: { Authorization: `Bearer ${ADMIN}` } });
    assert.equal((await res.json()).reports[0].is_dm, 1);
  });

  test("direct messages respect membership and blocks", async () => {
    const a = connect(main.port, "alice:1:80");
    const b = connect(main.port, "bob:3:80");
    const other = connect(main.port, "zed:5:81");
    await Promise.all([a, b, other].map((x) => x.next("welcome")));
    for (const [login, code] of [["zed", "not_member"], ["alice", "self"]]) {
      a.send({ type: "dm", login, body: "x" });
      assert.equal((await a.next("error")).code, code);
    }

    b.send({ type: "block", login: "alice" });
    await b.next("ok");
    a.send({ type: "dm", login: "bob", body: "hidden" });
    assert.equal((await a.next("dm")).message.body, "hidden");
    b.send({ type: "open", login: "alice" });
    assert.deepEqual((await b.next("thread")).messages, []);
    assert.equal(b.queue.some((m) => m.type === "dm"), false);
    b.send({ type: "dm", login: "alice", body: "x" });
    assert.equal((await b.next("error")).code, "you_blocked");

    b.send({ type: "leave" });
    assert.equal(await b.closed, 4001);
    a.send({ type: "dm", login: "bob", body: "gone?" });
    assert.deepEqual(await a.next("error"), { type: "error", code: "not_member", login: "bob" });
  });

  test("only the author can delete a message, for everyone", async () => {
    const [a, b, c] = ["alice:1:90", "bob:3:90", "carol:4:90"].map((t) => connect(main.port, t));
    await Promise.all([a, b, c].map((x) => x.next("welcome")));
    a.send({ type: "send", body: "typo" });
    const { message: room } = await b.next("message");
    a.send({ type: "dm", login: "bob", body: "secret typo" });
    const { message: dm } = await b.next("dm");

    b.send({ type: "report", message_id: room.id });
    await b.next("ok");
    for (const id of [room.id, dm.id]) {
      b.send({ type: "delete", message_id: id });
      assert.equal((await b.next("error")).code, "unknown_message");
    }

    a.send({ type: "delete", message_id: room.id });
    assert.deepEqual(await b.next("deleted"), { type: "deleted", id: room.id });
    assert.equal((await c.next("deleted")).id, room.id);
    a.send({ type: "delete", message_id: dm.id });
    assert.deepEqual(await b.next("deleted"), { type: "deleted", id: dm.id, threads: [] });
    await a.next("ok");
    await a.next("ok");
    // Carol must not learn that a direct message existed.
    c.send({ type: "send", body: "marker" });
    await c.next("message");
    assert.equal(c.queue.some((m) => m.type === "deleted"), false);

    const again = await connect(main.port, "bob:3:90").next("welcome");
    assert.deepEqual([again.messages.map((m) => m.body), again.threads], [["marker"], []]);
    const res = await fetch(`http://127.0.0.1:${main.port}/chat/admin/reports?campus_id=90`, { headers: { Authorization: `Bearer ${ADMIN}` } });
    assert.equal((await res.json()).reports[0].body, "typo");
  });

  test("project rooms admit only registered students and keep to their members", async () => {
    const a = connect(main.port, "alice:1:100::42cursus-minishell,libft!");
    const b = connect(main.port, "bob:3:100::42next-minishell");
    const c = connect(main.port, "carol:4:100::libft");
    const d = connect(main.port, "dan:5:100::minishell"); // registered, never joins
    const far = connect(main.port, "zed:6:101::minishell"); // another campus
    const [wa] = await Promise.all([a, b, c, d, far].map((x) => x.next("welcome")));
    assert.deepEqual(wa.rooms.map((r) => [r.slug, r.active, r.joined]), [["minishell", true, false], ["libft", false, false]]);

    c.send({ type: "join", room: "minishell" });
    assert.deepEqual(await c.next("error"), { type: "error", code: "not_registered", room: "minishell" });
    a.send({ type: "send", room: "minishell", body: "x" });
    assert.equal((await a.next("error")).code, "not_in_room");

    far.send({ type: "join", room: "minishell" });
    await far.next("room");
    a.send({ type: "join", room: "minishell" });
    assert.deepEqual((await a.next("room")).members, ["alice"]);
    b.send({ type: "join", room: "42next-minishell" });
    assert.deepEqual((await b.next("room")).members, ["alice", "bob"]);

    a.send({ type: "send", room: "minishell", body: "team?" });
    const { message } = await b.next("message");
    assert.deepEqual([message.room, message.login, message.body], ["minishell", "alice", "team?"]);
    c.send({ type: "report", message_id: message.id });
    assert.equal((await c.next("error")).code, "unknown_message");
    c.send({ type: "send", body: "campus marker" });
    await d.next("message");
    for (const x of [c, d, far]) assert.equal(JSON.stringify(x.queue).includes("team?"), false);
    assert.equal((await connect(main.port, "eve:7:100").next("welcome")).messages.some((m) => m.body === "team?"), false);

    b.send({ type: "part", room: "minishell" });
    assert.equal((await b.next("rooms")).rooms[0].joined, true); // from joining
    assert.equal((await b.next("rooms")).rooms[0].joined, false);
    b.queue.length = 0;
    a.send({ type: "send", room: "minishell", body: "after part" });
    b.send({ type: "join", room: "minishell" });
    assert.equal(b.queue.some((m) => m.type === "message"), false);
    assert.deepEqual((await b.next("room")).messages.map((m) => m.body), ["team?", "after part"]);
  });

  test("project rooms track unread, mentions, blocks, deletion and lost registration", async () => {
    const a = connect(main.port, "alice:1:110::minishell");
    const b = connect(main.port, "bob:3:110::minishell");
    await Promise.all([a, b].map((x) => x.next("welcome")));
    for (const x of [a, b]) { x.send({ type: "join", room: "minishell" }); await x.next("room"); }
    b.ws.close();
    await a.next("leave");
    const ids = [];
    for (const body of ["one", "hey @bobby", "hey @Bob!"]) {
      a.send({ type: "send", room: "minishell", body });
      ids.push((await a.next("message")).message.id);
    }
    const b2 = connect(main.port, "bob:3:110::minishell");
    const [room] = (await b2.next("welcome")).rooms;
    assert.deepEqual([room.joined, room.unread, room.mentioned], [true, 3, true]);
    a.send({ type: "delete", message_id: ids[2] });
    const [after] = (await b2.next("deleted")).rooms;
    assert.deepEqual([after.unread, after.mentioned], [2, false]);
    b2.send({ type: "read", room: "minishell", message_id: ids[1] });
    assert.equal((await b2.next("read")).room, "minishell");
    b2.send({ type: "block", login: "alice" });
    assert.equal((await b2.next("history")).rooms[0].unread, 0);
    b2.send({ type: "join", room: "minishell" });
    assert.deepEqual((await b2.next("room")).messages, []);

    // Unregistering from the project on 42 removes access on the next connect.
    const b3 = connect(main.port, "bob:3:110::libft");
    assert.deepEqual((await b3.next("welcome")).rooms.map((r) => r.slug), ["libft"]);
    b3.send({ type: "send", room: "minishell", body: "x" });
    assert.equal((await b3.next("error")).code, "not_in_room");
  });

  test("the chat list gets last messages and a lasting campus read position", async () => {
    const a = connect(main.port, "alice:1:120::minishell");
    await a.next("welcome");
    a.send({ type: "send", body: "before bob" });
    await a.next("message");
    const b = connect(main.port, "bob:3:120::minishell");
    const first = await b.next("welcome");
    assert.equal(first.campus_read, first.messages.at(-1).id); // nothing unread for a new member

    for (const x of [a, b]) { x.send({ type: "join", room: "minishell" }); await x.next("room"); }
    a.send({ type: "send", room: "minishell", body: "in the room" });
    a.send({ type: "dm", login: "bob", body: "x".repeat(300) });
    a.send({ type: "send", body: "one" });
    a.send({ type: "send", body: "two" });
    const [one] = [(await b.next("message")), (await b.next("message"))].map((m) => m.message).filter((m) => !m.room);
    await b.next("dm");
    b.send({ type: "dm", login: "alice", body: "answer" });
    await b.next("dm");
    await a.next("dm");
    b.send({ type: "read", message_id: one.id });
    assert.deepEqual(await b.next("read"), { type: "read", id: one.id });

    const again = await connect(main.port, "bob:3:120::minishell").next("welcome");
    assert.equal(again.campus_read, one.id);
    assert.deepEqual(again.messages.map((m) => m.body), ["before bob", "one", "two"]);
    const [thread] = again.threads;
    assert.deepEqual([thread.login, thread.unread, thread.last.login, thread.last.body], ["alice", 1, "bob", "answer"]);
    assert.deepEqual([again.rooms[0].last.login, again.rooms[0].last.body], ["alice", "in the room"]);
    b.send({ type: "dm", login: "alice", body: "x".repeat(300) });
    await b.next("dm");
    const long = await connect(main.port, "bob:3:120::minishell").next("welcome");
    assert.equal(long.threads[0].last.body.length, 120);
    b.send({ type: "block", login: "alice" });
    assert.equal((await b.next("history")).rooms[0].last, undefined);
  });

  test("messages expire after the retention window", async () => {
    const a = connect(short.port, "alice:1:60");
    await a.next("welcome");
    a.send({ type: "send", body: "brief" });
    await a.next("message");
    const early = connect(short.port, "bob:3:60");
    assert.equal((await early.next("welcome")).messages.length, 1);
    a.send({ type: "dm", login: "bob", body: "longer" });
    await a.next("dm");
    const p = connect(short.port, "pam:6:60::minishell");
    await p.next("welcome");
    p.send({ type: "join", room: "minishell" });
    p.send({ type: "send", room: "minishell", body: "longer too" });
    await p.next("message");
    await sleep(2600);
    const late = connect(short.port, "bob:3:60");
    const mid = await late.next("welcome");
    assert.deepEqual([mid.messages.length, mid.threads.length], [0, 1]);
    await sleep(2200);
    const last = connect(short.port, "bob:3:60");
    assert.equal((await last.next("welcome")).threads.length, 0);

    // Expired rows must be gone from storage too, not just filtered out of replies.
    const files = readdirSync(short.state, { recursive: true }).filter((f) => f.includes("CampusRoom") && f.endsWith(".sqlite"));
    let checked = 0;
    for (const f of files) {
      const db = new DatabaseSync(join(short.state, f), { readOnly: true });
      if (db.prepare("SELECT 1 FROM sqlite_master WHERE name = 'messages'").get()) {
        assert.equal(db.prepare("SELECT COUNT(*) AS n FROM messages").get().n, 0);
        checked++;
      }
      db.close();
    }
    assert.equal(checked, 1);
  });
});

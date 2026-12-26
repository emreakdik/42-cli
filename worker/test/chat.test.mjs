// End-to-end chat tests against a local `wrangler dev` and a mock 42 API: node --test worker/test/
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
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
      if ((await fetch(`http://127.0.0.1:${port}/health`)).ok) return { port, stop };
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

let api, main, short;
before(async () => {
  api = await startMock42();
  const apiPort = api.address().port;
  [main, short] = await Promise.all([startWorker(apiPort), startWorker(apiPort, ["CHAT_RETENTION_HOURS:0.0006"])]);
});
after(async () => {
  await Promise.all([main?.stop(), short?.stop()]);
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
    assert.deepEqual(await a.next("history"), { type: "history", messages: [], blocked: ["bob"] });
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

  test("messages expire after the retention window", async () => {
    const a = connect(short.port, "alice:1:60");
    await a.next("welcome");
    a.send({ type: "send", body: "brief" });
    await a.next("message");
    const early = connect(short.port, "bob:3:60");
    assert.equal((await early.next("welcome")).messages.length, 1);
    await sleep(2600);
    const late = connect(short.port, "carol:4:60");
    assert.equal((await late.next("welcome")).messages.length, 0);
  });
});

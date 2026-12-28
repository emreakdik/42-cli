// Run with: node --test worker/test/*.test.js
import assert from "node:assert/strict";
import { registerHooks } from "node:module";
import { beforeEach, test } from "node:test";

// index.js also exports the chat room, whose base class exists only in the Workers runtime.
registerHooks({
  resolve: (specifier, context, next) =>
    next(specifier === "cloudflare:workers" ? "data:text/javascript,export class DurableObject {}" : specifier, context),
});
const { default: worker } = await import("../src/index.js");

const LIST = "https://broker.test/cache/v2/cursus/21/projects?page[number]=1";
let store;
let upstream;
let calls;
let infoCalls;
let tokens; // what 42 knows: token -> seconds left
let token;
let serial = 0;
let start; // a new day for every test, because the worker keeps its refresh locks
let background;

beforeEach(() => {
  store = new Map();
  calls = 0;
  infoCalls = 0;
  background = [];
  start = Date.parse("2026-01-01T00:00:00Z") + serial * 86_400_000;
  tokenInfo = infoFrom42;
  // The worker remembers tokens between requests, so every test uses its own.
  token = `test-token-${String(++serial).padStart(10, "0")}`;
  tokens = new Map([[token, 7200]]);
  globalThis.caches = {
    default: {
      match: async (req) => store.get(req.url)?.clone(),
      put: async (req, resp) => void store.set(req.url, resp),
      delete: async (req) => store.delete(req.url),
    },
  };
  globalThis.fetch = async (url, init) => {
    if (url === "https://api.intra.42.fr/oauth/token/info") {
      infoCalls++;
      return tokenInfo(init);
    }
    calls++;
    return upstream(url, init);
  };
});

let tokenInfo;
const bearer = (init) => init.headers.Authorization.slice("Bearer ".length);
const infoFrom42 = async (init) => {
  const left = tokens.get(bearer(init)) ?? 0;
  return left > 0
    ? Response.json({ resource_owner_id: 1, expires_in_seconds: left })
    : Response.json({ error: "invalid_request" }, { status: 401 });
};
const listFrom42 = async (_url, init) =>
  (tokens.get(bearer(init)) ?? 0) > 0
    ? new Response('["login"]', { status: 200 })
    : Response.json({ error: "The access token is invalid" }, { status: 401 });

const get = (url = LIST, headers = {}, app = worker) =>
  app.fetch(
    new Request(url, { headers: { Authorization: `Bearer ${token}`, ...headers } }),
    {},
    { waitUntil: (p) => void background.push(p) },
  );

test("forwards the list size on a miss and on a hit", async () => {
  upstream = async () => new Response("[1,2]", { status: 200, headers: { "X-Total": "522" } });
  const miss = await get();
  assert.equal(miss.headers.get("X-Cache"), "MISS");
  assert.equal(miss.headers.get("X-Total"), "522");
  const hit = await get();
  assert.equal(hit.headers.get("X-Cache"), "HIT");
  assert.equal(hit.headers.get("X-Total"), "522");
  assert.equal(await hit.text(), "[1,2]");
  assert.equal(calls, 1);
});

test("omits the list size when 42 does not send one", async () => {
  upstream = async () => new Response("{}", { status: 200 });
  assert.equal((await get()).headers.get("X-Total"), null);
});

test("gives up on 42 before the CLI gives up on the worker", async (t) => {
  let asked = 0;
  t.mock.method(AbortSignal, "timeout", (ms) => {
    asked = ms;
    return AbortSignal.abort(new DOMException("timeout", "TimeoutError"));
  });
  upstream = async (_url, init) => {
    init.signal.throwIfAborted();
  };
  t.mock.method(console, "error", () => {});
  const resp = await get();
  assert.equal(resp.status, 502);
  assert.equal(asked, 9000);
});

test("still rejects personal routes and missing tokens", async () => {
  upstream = async () => assert.fail("must not reach 42");
  assert.equal((await get("https://broker.test/cache/v2/me")).status, 403);
  assert.equal((await get(LIST, { Authorization: "" })).status, 401);
});

// Cached answers must only reach people who hold a working 42 token.

const as = (value) => ({ Authorization: `Bearer ${value}` });
const REFRESH = { "X-No-Cache": "1" };

// fillCache stores the list using somebody else's token and moves the clock forward.
async function fillCache(t, ageSeconds = 0) {
  t.mock.method(console, "error", () => {});
  t.mock.timers.enable({ apis: ["Date"], now: start });
  upstream = listFrom42;
  const owner = `${token}-owner`;
  tokens.set(owner, 7200);
  assert.equal((await get(LIST, as(owner))).headers.get("X-Cache"), "MISS");
  t.mock.timers.setTime(start + ageSeconds * 1000);
  calls = 0;
}

async function assertRefused(resp, status = 401) {
  assert.equal(resp.status, status);
  assert.doesNotMatch(await resp.text(), /login/);
}

for (const [label, age, xCache] of [["HIT", 0, "HIT"], ["STALE", 1900, "STALE"]]) {
  test(`${label}: a valid token reads the cache and is checked once`, async (t) => {
    await fillCache(t, age);
    upstream = async () => new Response("", { status: 500 }); // keep the copy stale
    for (let i = 0; i < 3; i++) {
      const resp = await get();
      assert.equal(resp.headers.get("X-Cache"), xCache);
      assert.equal(await resp.text(), '["login"]');
    }
    assert.equal(infoCalls, 1);
  });

  test(`${label}: a made-up token is refused`, async (t) => {
    await fillCache(t, age);
    await assertRefused(await get(LIST, as("made-up-token-0123456789")));
    assert.equal(background.length, 0);
  });

  test(`${label}: an expired token is refused, even right after it worked`, async (t) => {
    await fillCache(t, age);
    tokens.set(token, 30);
    assert.equal((await get()).headers.get("X-Cache"), xCache);
    tokens.set(token, 0);
    t.mock.timers.setTime(Date.now() + 31_000);
    await assertRefused(await get());
  });

  test(`${label}: nothing is served when 42 cannot check the token`, async (t) => {
    await fillCache(t, age);
    tokenInfo = async () => new Response("", { status: 500 });
    await assertRefused(await get(), 503);
    tokenInfo = async () => new Response("", { status: 429 });
    await assertRefused(await get(), 429);
    tokenInfo = async () => { throw new DOMException("timeout", "TimeoutError"); };
    await assertRefused(await get(), 503);
  });
}

for (const [label, fail] of [
  ["5xx", async () => new Response("", { status: 503 })],
  ["429", async () => new Response("", { status: 429 })],
  ["timeout", async () => { throw new DOMException("timeout", "TimeoutError"); }],
]) {
  test(`STALE-IF-ERROR on ${label}: a recently checked token gets the old copy`, async (t) => {
    await fillCache(t);
    await get();
    upstream = fail;
    const resp = await get(LIST, REFRESH);
    assert.equal(resp.headers.get("X-Cache"), "STALE-IF-ERROR");
    assert.equal(await resp.text(), '["login"]');
  });

  test(`STALE-IF-ERROR on ${label}: made-up and expired tokens get the error`, async (t) => {
    await fillCache(t);
    tokens.set(token, 30);
    await get();
    tokens.set(token, 0);
    t.mock.timers.setTime(Date.now() + 31_000);
    upstream = fail;
    infoCalls = 0;
    for (const headers of [REFRESH, { ...REFRESH, ...as("made-up-token-0123456789") }]) {
      const resp = await get(LIST, headers);
      assert.notEqual(resp.headers.get("X-Cache"), "STALE-IF-ERROR");
      await assertRefused(resp, label === "timeout" ? 502 : label === "429" ? 429 : 503);
    }
    assert.equal(infoCalls, 0, "a failing 42 must not get a second request");
  });
}

test("a miss proves the token, but not for longer than a minute", async (t) => {
  await fillCache(t);
  const owner = as(`${token}-owner`);
  assert.equal((await get(LIST, owner)).headers.get("X-Cache"), "HIT");
  assert.equal(infoCalls, 0);
  t.mock.timers.setTime(start + 61_000);
  assert.equal((await get(LIST, owner)).headers.get("X-Cache"), "HIT");
  assert.equal(infoCalls, 1);
});

test("a stale answer costs 42 one request: first the check, then the refresh", async (t) => {
  await fillCache(t, 1900);
  assert.equal((await get()).headers.get("X-Cache"), "STALE");
  assert.deepEqual([infoCalls, calls], [1, 0]);
  assert.equal((await get()).headers.get("X-Cache"), "STALE");
  await Promise.all(background);
  assert.deepEqual([infoCalls, calls], [1, 1]);
  assert.equal((await get()).headers.get("X-Cache"), "HIT");
});

test("parallel requests with one token ask 42 once", async (t) => {
  await fillCache(t);
  tokenInfo = async (init) => {
    await new Promise((resolve) => setTimeout(resolve, 20));
    return infoFrom42(init);
  };
  const valid = await Promise.all([get(), get(), get(), get()]);
  assert.deepEqual(valid.map((r) => r.status), [200, 200, 200, 200]);
  assert.equal(infoCalls, 1);
  const bad = as("made-up-token-0123456789");
  const refused = await Promise.all([get(LIST, bad), get(LIST, bad), get(LIST, bad)]);
  assert.deepEqual(refused.map((r) => r.status), [401, 401, 401]);
  assert.equal(infoCalls, 2);
});

test("a new isolate reuses the check, and only the token hash is stored", async (t) => {
  await fillCache(t);
  await get();
  const { default: fresh } = await import("../src/index.js?isolate=2");
  assert.equal((await get(LIST, {}, fresh)).headers.get("X-Cache"), "HIT");
  assert.equal(infoCalls, 1);
  for (const [key, resp] of store) {
    const text = [key, ...[...resp.headers].flat(), await resp.clone().text()].join(" ");
    assert.ok(!text.includes(token), "the token must not be stored");
  }
});

test("answers are not cacheable between the worker and the client", async (t) => {
  await fillCache(t);
  for (const headers of [{}, REFRESH]) {
    assert.equal((await get(LIST, headers)).headers.get("Cache-Control"), "private, no-store");
  }
});

test("a refresh does not shorten the trust from an earlier check", async (t) => {
  await fillCache(t);
  await get();
  await get(LIST, REFRESH);
  t.mock.timers.setTime(start + 120_000);
  assert.equal((await get()).headers.get("X-Cache"), "HIT");
  assert.equal(infoCalls, 1);
});

test("a token that 42 rejects loses its trust at once", async (t) => {
  await fillCache(t);
  await get();
  tokens.set(token, 0);
  await assertRefused(await get(LIST, REFRESH));
  await assertRefused(await get());
});

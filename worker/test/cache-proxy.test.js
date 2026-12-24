// Run with: node --test worker/test/*.test.js
import assert from "node:assert/strict";
import { beforeEach, test } from "node:test";
import worker from "../src/index.js";

const LIST = "https://broker.test/cache/v2/cursus/21/projects?page[number]=1";
let store;
let upstream;
let calls;

beforeEach(() => {
  store = new Map();
  calls = 0;
  globalThis.caches = {
    default: {
      match: async (req) => store.get(req.url)?.clone(),
      put: async (req, resp) => void store.set(req.url, resp),
    },
  };
  globalThis.fetch = async (url, init) => {
    calls++;
    return upstream(url, init);
  };
});

const get = (url = LIST, headers = {}) =>
  worker.fetch(
    new Request(url, { headers: { Authorization: "Bearer test-token-0123456789", ...headers } }),
    {},
    { waitUntil() {} },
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

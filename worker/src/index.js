import { handleChatAdmin, handleChatConnect } from "./chat.js";

export { CampusRoom } from "./chat.js";

const FT_API_BASE = "https://api.intra.42.fr";
const OAUTH_SCOPES = "public projects profile";
const UPSTREAM_TIMEOUT_MS = 8000;
// Must stay below the CLI's 10s edge timeout, or the CLI gives up before a slow answer arrives.
const PROXY_TIMEOUT_MS = 9000;
const REVALIDATE_LOCK_MS = 10000;
const TOKEN_CHECK_TIMEOUT_MS = 3000;
const TOKEN_CHECK_POLL_MS = 25;
// How long a token is trusted after 42 confirmed it (never past its own expiry).
const TOKEN_TRUST_MS = 5 * 60 * 1000;
// Shorter when only a data request succeeded, because that does not tell us the expiry.
const TOKEN_TRUST_UNKNOWN_EXPIRY_MS = 60 * 1000;

// Strict allowlist of shared, non-personal GET endpoints eligible for Cloudflare edge caching.
// Each route defines a fresh TTL and a stale-while-revalidate (swr) window in seconds.
// Personal endpoints (/v2/me, /v2/me/slots, etc.) and all mutations are never accepted here.
const CACHEABLE_ROUTES = [
  { name: "campus_locations", pattern: /^\/v2\/campus\/\d+\/locations$/, ttl: 25, swr: 60 },
  { name: "project_peers", pattern: /^\/v2\/projects\/\d+\/projects_users$/, ttl: 45, swr: 120 },
  { name: "campus_events", pattern: /^\/v2\/campus\/\d+\/events$/, ttl: 120, swr: 300 },
  { name: "project_detail", pattern: /^\/v2\/projects\/[^/]+$/, ttl: 600, swr: 1800 },
  { name: "cursus_projects", pattern: /^\/v2\/cursus\/\d+\/projects$/, ttl: 1800, swr: 3600 },
  { name: "project_data", pattern: /^\/v2\/project_data$/, ttl: 1800, swr: 3600 },
];

// Stores only plain epoch timestamps (never I/O objects or Promises) to prevent duplicate
// background SWR refreshes from firing simultaneously within the same Worker isolate.
const revalidateTimestamps = new Map();

// SHA-256 of a token -> epoch ms until which it is trusted. The token itself is never stored.
const trustedTokens = new Map();
// SHA-256 of a token -> { startedAt, status } of the check in progress. Plain data only: a Worker
// request must not await a Promise that belongs to another request.
const tokenChecks = new Map();

export default {
  async fetch(request, env, ctx) {
    const url = new URL(request.url);

    if ((request.method === "GET" || request.method === "HEAD") && url.pathname === "/health") {
      const body = request.method === "HEAD"
        ? null
        : JSON.stringify({ ok: true, service: "42-cli-broker", configured: !missingOAuthSecrets(env) });
      return new Response(body, {
        status: 200,
        headers: {
          "Content-Type": "application/json; charset=utf-8",
          "Cache-Control": "no-store",
        },
      });
    }

    if (request.method === "GET" && url.pathname === "/auth/login") {
      return handleAuthLogin(url, env);
    }

    if (request.method === "GET" && url.pathname === "/auth/callback") {
      return handleAuthCallback(url, env);
    }

    if (request.method === "POST" && url.pathname === "/auth/refresh") {
      return handleAuthRefresh(request, env);
    }

    if (request.method === "GET" && url.pathname.startsWith("/cache/v2/")) {
      return handleCachedProxy(request, url, ctx);
    }

    if (request.method === "GET" && url.pathname === "/chat/campus") {
      return handleChatConnect(request, env, ctx);
    }

    if (url.pathname.startsWith("/chat/admin/")) {
      return handleChatAdmin(request, url, env);
    }

    return jsonResponse({ error: "not_found" }, 404);
  },
};

function missingOAuthSecrets(env) {
  return !env || !env.FT_CLIENT_ID || !env.FT_CLIENT_SECRET;
}

async function handleAuthLogin(url, env) {
  if (missingOAuthSecrets(env)) {
    return jsonResponse({ error: "broker_not_configured" }, 503);
  }

  const state = (url.searchParams.get("state") || "").trim();
  const portRaw = (url.searchParams.get("port") || "8080").trim();
  const port = Number.parseInt(portRaw, 10);

  if (!state || state.length > 128 || !/^[a-zA-Z0-9._-]+$/.test(state)) {
    return jsonResponse({ error: "invalid_state" }, 400);
  }
  if (!Number.isInteger(port) || port < 1024 || port > 65535) {
    return jsonResponse({ error: "invalid_port" }, 400);
  }

  const signedState = await signPayload({ state, port, ts: Date.now() }, env.FT_CLIENT_SECRET);
  const callbackURL = `${url.origin}/auth/callback`;

  const authURL = new URL(`${FT_API_BASE}/oauth/authorize`);
  authURL.searchParams.set("client_id", env.FT_CLIENT_ID);
  authURL.searchParams.set("redirect_uri", callbackURL);
  authURL.searchParams.set("response_type", "code");
  authURL.searchParams.set("scope", OAUTH_SCOPES);
  authURL.searchParams.set("state", signedState);

  return Response.redirect(authURL.toString(), 302);
}

async function handleAuthCallback(url, env) {
  if (missingOAuthSecrets(env)) {
    return htmlError("42-cli auth broker is not configured yet.", 503);
  }

  const oauthErr = url.searchParams.get("error");
  if (oauthErr) {
    const desc = url.searchParams.get("error_description") || oauthErr;
    return htmlError(`Authorization failed: ${desc}`, 400);
  }

  const code = (url.searchParams.get("code") || "").trim();
  const signedState = (url.searchParams.get("state") || "").trim();
  if (!code || !signedState) {
    return htmlError("Missing OAuth authorization code or state.", 400);
  }

  const payload = await verifyPayload(signedState, env.FT_CLIENT_SECRET);
  if (!payload || !payload.state || !payload.port) {
    return htmlError("Invalid or expired authorization state. Please re-run 'intra auth login'.", 400);
  }
  if (Date.now() - Number(payload.ts || 0) > 10 * 60 * 1000) {
    return htmlError("Authorization session expired. Please re-run 'intra auth login'.", 400);
  }

  const callbackURL = `${url.origin}/auth/callback`;
  const form = new URLSearchParams({
    grant_type: "authorization_code",
    client_id: env.FT_CLIENT_ID,
    client_secret: env.FT_CLIENT_SECRET,
    code,
    redirect_uri: callbackURL,
  });

  const tokenResp = await fetch(`${FT_API_BASE}/oauth/token`, {
    method: "POST",
    headers: {
      "Content-Type": "application/x-www-form-urlencoded",
      Accept: "application/json",
      "User-Agent": "42-cli-broker/1.1",
    },
    body: form.toString(),
    signal: AbortSignal.timeout(UPSTREAM_TIMEOUT_MS),
  });

  if (!tokenResp.ok) {
    console.error(JSON.stringify({ event: "token_exchange_failed", status: tokenResp.status }));
    return htmlError("42 Intra rejected the authorization code. Please re-run 'intra auth login'.", 502);
  }

  const tok = await tokenResp.json();
  if (!tok.access_token) {
    return htmlError("42 Intra did not return an access token.", 502);
  }

  const localCallback = `http://127.0.0.1:${payload.port}/callback`;
  const html = `<!doctype html>
<html>
<head><meta charset="utf-8"><title>42-cli — Completing sign-in...</title></head>
<body style="font-family:system-ui,sans-serif;max-width:480px;margin:4rem auto;text-align:center;color:#333;">
  <h2>Completing 42-cli sign-in...</h2>
  <p>Sending your session securely to your local terminal.</p>
  <form id="cb" method="POST" action="${escapeHTML(localCallback)}">
    <input type="hidden" name="state" value="${escapeHTML(String(payload.state))}">
    <input type="hidden" name="access_token" value="${escapeHTML(String(tok.access_token || ""))}">
    <input type="hidden" name="refresh_token" value="${escapeHTML(String(tok.refresh_token || ""))}">
    <input type="hidden" name="token_type" value="${escapeHTML(String(tok.token_type || "bearer"))}">
    <input type="hidden" name="scope" value="${escapeHTML(String(tok.scope || ""))}">
    <input type="hidden" name="expires_in" value="${escapeHTML(String(tok.expires_in || 7200))}">
    <input type="hidden" name="created_at" value="${escapeHTML(String(tok.created_at || Math.floor(Date.now() / 1000)))}">
    <noscript><button type="submit">Continue to 42-cli</button></noscript>
  </form>
  <script>document.getElementById("cb").submit();</script>
</body>
</html>`;

  return new Response(html, {
    status: 200,
    headers: {
      "Content-Type": "text/html; charset=utf-8",
      "Cache-Control": "no-store",
      "Referrer-Policy": "no-referrer",
    },
  });
}

async function handleAuthRefresh(request, env) {
  if (missingOAuthSecrets(env)) {
    return jsonResponse({ error: "broker_not_configured" }, 503);
  }

  let body;
  try {
    body = await request.json();
  } catch {
    return jsonResponse({ error: "invalid_json" }, 400);
  }

  const refreshToken = typeof body?.refresh_token === "string" ? body.refresh_token.trim() : "";
  if (!refreshToken) {
    return jsonResponse({ error: "missing_refresh_token" }, 400);
  }

  const form = new URLSearchParams({
    grant_type: "refresh_token",
    client_id: env.FT_CLIENT_ID,
    client_secret: env.FT_CLIENT_SECRET,
    refresh_token: refreshToken,
  });

  const resp = await fetch(`${FT_API_BASE}/oauth/token`, {
    method: "POST",
    headers: {
      "Content-Type": "application/x-www-form-urlencoded",
      Accept: "application/json",
      "User-Agent": "42-cli-broker/1.1",
    },
    body: form.toString(),
    signal: AbortSignal.timeout(UPSTREAM_TIMEOUT_MS),
  });

  const raw = await resp.text();
  return new Response(raw, {
    status: resp.status,
    headers: {
      "Content-Type": "application/json; charset=utf-8",
      "Cache-Control": "no-store",
    },
  });
}

function shouldStartRevalidate(key, nowMs) {
  const prev = revalidateTimestamps.get(key) || 0;
  if (nowMs - prev < REVALIDATE_LOCK_MS) {
    return false;
  }
  if (revalidateTimestamps.size > 500) {
    revalidateTimestamps.clear();
  }
  revalidateTimestamps.set(key, nowMs);
  return true;
}

async function hashToken(authHeader) {
  const token = authHeader.slice("Bearer ".length).trim();
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(token));
  return base64urlEncode(new Uint8Array(digest));
}

// Not on the route allowlist, so no request can read or overwrite these entries.
function trustCacheKey(tokenHash) {
  return new Request(`${FT_API_BASE}/__42-cli/trusted-token/${tokenHash}`, { method: "GET" });
}

function trustInMemory(tokenHash, until) {
  if (trustedTokens.size > 1000) {
    trustedTokens.clear();
  }
  trustedTokens.set(tokenHash, until);
}

// Kept in memory for speed and in the edge cache so that a new isolate does not ask 42 again.
async function trustToken(cache, tokenHash, durationMs) {
  const until = Date.now() + durationMs;
  trustInMemory(tokenHash, until);
  const maxAge = Math.floor(durationMs / 1000);
  if (maxAge < 1) return;
  try {
    await cache.put(
      trustCacheKey(tokenHash),
      new Response(String(until), { headers: { "Cache-Control": `max-age=${maxAge}` } }),
    );
  } catch (err) {
    console.error(JSON.stringify({ event: "token_trust_store_failed", err: String(err) }));
  }
}

async function forgetToken(cache, tokenHash) {
  trustedTokens.delete(tokenHash);
  await cache.delete(trustCacheKey(tokenHash));
}

// isTokenTrusted never contacts 42.
async function isTokenTrusted(cache, tokenHash) {
  const now = Date.now();
  if ((trustedTokens.get(tokenHash) || 0) > now) return true;
  trustedTokens.delete(tokenHash);

  const stored = await cache.match(trustCacheKey(tokenHash));
  const until = stored ? Number(await stored.text()) : 0;
  if (!(until > now)) return false;
  trustInMemory(tokenHash, until);
  return true;
}

// checkToken asks 42 about a token and returns 200 (valid), 401 (invalid or expired), 429, or 503
// (42 could not tell). Parallel requests with the same token share one question to 42.
async function checkToken(cache, tokenHash, authHeader) {
  const running = tokenChecks.get(tokenHash);
  if (running) {
    // The time limit also covers a leader that was cancelled before it could report back.
    while (!running.status && Date.now() - running.startedAt < TOKEN_CHECK_TIMEOUT_MS) {
      await new Promise((resolve) => setTimeout(resolve, TOKEN_CHECK_POLL_MS));
    }
    if (!running.status && tokenChecks.get(tokenHash) === running) {
      tokenChecks.delete(tokenHash);
    }
    return running.status || 503;
  }

  const check = { startedAt: Date.now(), status: 0 };
  tokenChecks.set(tokenHash, check);
  try {
    check.status = await askTokenInfo(cache, tokenHash, authHeader);
  } catch (err) {
    console.error(JSON.stringify({ event: "token_check_failed", err: String(err) }));
    check.status = 503;
  } finally {
    if (tokenChecks.get(tokenHash) === check) {
      tokenChecks.delete(tokenHash);
    }
  }
  return check.status;
}

async function askTokenInfo(cache, tokenHash, authHeader) {
  const resp = await fetch(`${FT_API_BASE}/oauth/token/info`, {
    method: "GET",
    headers: {
      Authorization: authHeader,
      Accept: "application/json",
      "User-Agent": "42-cli-broker/1.1",
    },
    signal: AbortSignal.timeout(TOKEN_CHECK_TIMEOUT_MS),
  });
  if (resp.status === 401 || resp.status === 429) return resp.status;
  if (!resp.ok) return 503;

  const { expires_in_seconds: secondsLeft } = await resp.json();
  if (typeof secondsLeft !== "number") return 503;
  if (secondsLeft <= 0) return 401;
  await trustToken(cache, tokenHash, Math.min(secondsLeft * 1000, TOKEN_TRUST_MS));
  return 200;
}

function cachedResponse(cached, status, route, startedAt, extra = {}) {
  const resp = new Response(cached.body, cached);
  resp.headers.set("X-Cache", status);
  // "public" is meant for the edge cache only: anything in between would skip the token check.
  resp.headers.set("Cache-Control", "private, no-store");
  console.log(JSON.stringify({ event: "cache", status, route: route.name, ...extra, ms: Date.now() - startedAt }));
  return resp;
}

async function fetchAndStoreUpstream(cache, cacheKey, upstreamURL, authHeader, route) {
  const upstreamResp = await fetch(upstreamURL, {
    method: "GET",
    headers: {
      Authorization: authHeader,
      Accept: "application/json",
      "User-Agent": "42-cli-broker/1.1",
    },
    signal: AbortSignal.timeout(PROXY_TIMEOUT_MS),
  });

  if (!upstreamResp.ok) {
    return { ok: false, status: upstreamResp.status, resp: upstreamResp };
  }

  const bodyBytes = await upstreamResp.arrayBuffer();
  const totalAge = route.ttl + route.swr;
  const headers = {
    "Content-Type": "application/json; charset=utf-8",
    "Cache-Control": `public, max-age=${totalAge}`,
    "X-Cached-At": String(Date.now()),
  };
  // The CLI plans parallel page downloads from the list size.
  const total = upstreamResp.headers.get("X-Total");
  if (total) headers["X-Total"] = total;
  await cache.put(cacheKey, new Response(bodyBytes, { status: 200, headers }));
  return { ok: true, status: 200, bodyBytes, headers };
}

async function trustedFallback(cache, cacheKey, tokenHash) {
  return (await isTokenTrusted(cache, tokenHash)) ? cache.match(cacheKey) : undefined;
}

async function handleCachedProxy(request, url, ctx) {
  const startedAt = Date.now();
  const authHeader = (request.headers.get("Authorization") || "").trim();
  if (!authHeader.startsWith("Bearer ") || authHeader.length < 16) {
    return jsonResponse({ error: "unauthorized" }, 401);
  }

  const apiPath = url.pathname.slice("/cache".length);
  const route = CACHEABLE_ROUTES.find((r) => r.pattern.test(apiPath));
  if (!route) {
    return jsonResponse({ error: "route_not_cacheable" }, 403);
  }

  const sortedParams = new URLSearchParams(url.searchParams);
  sortedParams.sort();
  const qs = sortedParams.toString();
  const upstreamURL = `${FT_API_BASE}${apiPath}${qs ? "?" + qs : ""}`;

  const cache = caches.default;
  const cacheKey = new Request(upstreamURL, { method: "GET" });
  const bypassCache = request.headers.get("X-No-Cache") === "1";

  const tokenHash = await hashToken(authHeader);

  let cached = null;
  let trusted = false;
  if (!bypassCache) {
    [cached, trusted] = await Promise.all([cache.match(cacheKey), isTokenTrusted(cache, tokenHash)]);
  }

  // On a miss 42 checks the token itself, so only cached data needs a check here.
  if (cached) {
    if (!trusted) {
      const status = await checkToken(cache, tokenHash, authHeader);
      if (status !== 200) {
        console.log(JSON.stringify({ event: "cache", status: "DENIED", route: route.name, upstream: status, ms: Date.now() - startedAt }));
        const error = { 401: "unauthorized", 429: "rate_limited" }[status] || "token_check_unavailable";
        return jsonResponse({ error }, status);
      }
    }

    const cachedAt = Number.parseInt(cached.headers.get("X-Cached-At") || "0", 10);
    const ageSec = cachedAt > 0 ? (Date.now() - cachedAt) / 1000 : 0;

    if (ageSec <= route.ttl) {
      return cachedResponse(cached, "HIT", route, startedAt);
    }

    // Within SWR window: return stale immediately and refresh once in background. If this request
    // already asked 42 about the token, the next one refreshes: one call must not cost two.
    if (trusted && shouldStartRevalidate(upstreamURL, Date.now())) {
      ctx.waitUntil(
        fetchAndStoreUpstream(cache, cacheKey, upstreamURL, authHeader, route)
          .catch((err) => {
            console.error(JSON.stringify({ event: "swr_refresh_failed", route: route.name, err: String(err) }));
          }),
      );
    }
    return cachedResponse(cached, "STALE", route, startedAt);
  }

  // Cache miss (or explicit X-No-Cache): fetch upstream with timeout and stale-if-error fallback.
  // The fallback is only for tokens that are already trusted; a failing 42 is not asked again.
  try {
    const res = await fetchAndStoreUpstream(cache, cacheKey, upstreamURL, authHeader, route);
    if (res.ok) {
      // Keep a longer trust from an earlier token check.
      if (!(await isTokenTrusted(cache, tokenHash))) {
        await trustToken(cache, tokenHash, TOKEN_TRUST_UNKNOWN_EXPIRY_MS);
      }
      return cachedResponse(new Response(res.bodyBytes, { status: 200, headers: res.headers }), "MISS", route, startedAt);
    }

    if (res.status === 401) {
      await forgetToken(cache, tokenHash);
    }

    // If upstream returned 429/5xx during a forced refresh, serve any cached copy if present.
    if (bypassCache && (res.status === 429 || res.status >= 500)) {
      const fallback = await trustedFallback(cache, cacheKey, tokenHash);
      if (fallback) {
        return cachedResponse(fallback, "STALE-IF-ERROR", route, startedAt, { upstream: res.status });
      }
    }

    console.log(JSON.stringify({ event: "cache", status: "BYPASS", route: route.name, upstream: res.status, ms: Date.now() - startedAt }));
    return new Response(res.resp.body, {
      status: res.status,
      headers: {
        "Content-Type": res.resp.headers.get("Content-Type") || "application/json",
        "Cache-Control": "no-store",
        "X-Cache": "BYPASS",
      },
    });
  } catch (err) {
    console.error(JSON.stringify({ event: "upstream_error", route: route.name, err: String(err) }));
    const fallback = await trustedFallback(cache, cacheKey, tokenHash);
    if (fallback) {
      return cachedResponse(fallback, "STALE-IF-ERROR", route, startedAt);
    }
    return jsonResponse({ error: "upstream_unavailable" }, 502);
  }
}

async function importHMACKey(secret) {
  return crypto.subtle.importKey(
    "raw",
    new TextEncoder().encode(secret),
    { name: "HMAC", hash: "SHA-256" },
    false,
    ["sign", "verify"],
  );
}

async function signPayload(obj, secret) {
  const data = base64urlEncode(new TextEncoder().encode(JSON.stringify(obj)));
  const key = await importHMACKey(secret);
  const sig = await crypto.subtle.sign("HMAC", key, new TextEncoder().encode(data));
  return `${data}.${base64urlEncode(new Uint8Array(sig))}`;
}

async function verifyPayload(token, secret) {
  const parts = token.split(".");
  if (parts.length !== 2) return null;
  const [data, sigB64] = parts;
  try {
    const key = await importHMACKey(secret);
    const sigBytes = base64urlDecode(sigB64);
    const valid = await crypto.subtle.verify("HMAC", key, sigBytes, new TextEncoder().encode(data));
    if (!valid) return null;
    const jsonStr = new TextDecoder().decode(base64urlDecode(data));
    return JSON.parse(jsonStr);
  } catch {
    return null;
  }
}

function base64urlEncode(bytes) {
  let bin = "";
  for (let i = 0; i < bytes.length; i++) {
    bin += String.fromCharCode(bytes[i]);
  }
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "");
}

function base64urlDecode(str) {
  const pad = str.length % 4 === 0 ? "" : "=".repeat(4 - (str.length % 4));
  const b64 = str.replace(/-/g, "+").replace(/_/g, "/") + pad;
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) {
    out[i] = bin.charCodeAt(i);
  }
  return out;
}

function escapeHTML(s) {
  return s
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

function jsonResponse(obj, status) {
  return new Response(JSON.stringify(obj), {
    status,
    headers: {
      "Content-Type": "application/json; charset=utf-8",
      "Cache-Control": "no-store",
    },
  });
}

function htmlError(message, status) {
  return new Response(
    `<!doctype html><html><body style="font-family:system-ui,sans-serif;max-width:480px;margin:4rem auto;text-align:center;"><h2>42-cli</h2><p>${escapeHTML(message)}</p></body></html>`,
    {
      status,
      headers: {
        "Content-Type": "text/html; charset=utf-8",
        "Cache-Control": "no-store",
      },
    },
  );
}

const FT_API_BASE = "https://api.intra.42.fr";
const OAUTH_SCOPES = "public projects profile";

// Strict allowlist of shared, non-personal GET endpoints eligible for Cloudflare edge caching.
// Personal endpoints (/v2/me, /v2/me/slots, etc.) and all mutations are never accepted here.
const CACHEABLE_ROUTES = [
  { pattern: /^\/v2\/campus\/\d+\/locations$/, ttl: 25 },
  { pattern: /^\/v2\/projects\/\d+\/projects_users$/, ttl: 45 },
  { pattern: /^\/v2\/campus\/\d+\/events$/, ttl: 120 },
  { pattern: /^\/v2\/projects\/[^/]+$/, ttl: 600 },
  { pattern: /^\/v2\/cursus\/\d+\/projects$/, ttl: 1800 },
  { pattern: /^\/v2\/project_data$/, ttl: 1800 },
];

export default {
  async fetch(request, env, ctx) {
    const url = new URL(request.url);

    if (request.method === "GET" && url.pathname === "/health") {
      return jsonResponse({ ok: true, service: "42-cli-broker" }, 200);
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
      "User-Agent": "42-cli-broker/1.0",
    },
    body: form.toString(),
  });

  if (!tokenResp.ok) {
    console.error(JSON.stringify({ event: "token_exchange_failed", status: tokenResp.status }));
    return htmlError("42 Intra rejected the authorization code. Please re-run 'intra auth login'.", 502);
  }

  const tok = await tokenResp.json();
  if (!tok.access_token) {
    return htmlError("42 Intra did not return an access token.", 502);
  }

  // Deliver tokens to the student's local CLI via auto-submitting POST form to 127.0.0.1
  // so tokens never appear in URL query strings or browser history.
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
      "User-Agent": "42-cli-broker/1.0",
    },
    body: form.toString(),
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

async function handleCachedProxy(request, url, ctx) {
  const authHeader = (request.headers.get("Authorization") || "").trim();
  if (!authHeader.startsWith("Bearer ") || authHeader.length < 16) {
    return jsonResponse({ error: "unauthorized" }, 401);
  }

  const apiPath = url.pathname.slice("/cache".length); // "/v2/..."
  const matchedRoute = CACHEABLE_ROUTES.find((r) => r.pattern.test(apiPath));
  if (!matchedRoute) {
    return jsonResponse({ error: "route_not_cacheable" }, 403);
  }

  // Canonicalize query params for high cache hit ratio across clients.
  const sortedParams = new URLSearchParams(url.searchParams);
  sortedParams.sort();
  const qs = sortedParams.toString();
  const upstreamURL = `${FT_API_BASE}${apiPath}${qs ? "?" + qs : ""}`;

  // Cache key uses only the canonical public URL (never includes caller Authorization).
  const cache = caches.default;
  const cacheKey = new Request(upstreamURL, { method: "GET" });

  const bypassCache = request.headers.get("X-No-Cache") === "1";
  if (!bypassCache) {
    const cached = await cache.match(cacheKey);
    if (cached) {
      const hitResp = new Response(cached.body, cached);
      hitResp.headers.set("X-Cache", "HIT");
      return hitResp;
    }
  }

  const upstreamResp = await fetch(upstreamURL, {
    method: "GET",
    headers: {
      Authorization: authHeader,
      Accept: "application/json",
      "User-Agent": "42-cli-broker/1.0",
    },
  });

  if (!upstreamResp.ok) {
    return new Response(upstreamResp.body, {
      status: upstreamResp.status,
      headers: {
        "Content-Type": upstreamResp.headers.get("Content-Type") || "application/json",
        "Cache-Control": "no-store",
        "X-Cache": "BYPASS",
      },
    });
  }

  const bodyBytes = await upstreamResp.arrayBuffer();
  const cacheHeaders = {
    "Content-Type": "application/json; charset=utf-8",
    "Cache-Control": `public, max-age=${matchedRoute.ttl}`,
  };
  const toCache = new Response(bodyBytes, { status: 200, headers: cacheHeaders });
  ctx.waitUntil(cache.put(cacheKey, toCache.clone()));

  const clientResp = new Response(bodyBytes, { status: 200, headers: cacheHeaders });
  clientResp.headers.set("X-Cache", "MISS");
  return clientResp;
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

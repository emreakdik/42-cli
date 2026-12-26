import { DurableObject } from "cloudflare:workers";

// Campus chat: one CampusRoom Durable Object per 42 campus, reached over a WebSocket.
// Identity and campus always come from 42 Intra (never from the client).

const DEFAULT_FT_API_BASE = "https://api.intra.42.fr";
const UPSTREAM_TIMEOUT_MS = 8000;
const IDENTITY_TTL_SECONDS = 300;

const DEFAULT_RETENTION_HOURS = 24;
const REPORT_RETENTION_MS = 7 * 24 * 60 * 60 * 1000;
const HISTORY_LIMIT = 100;
const MAX_BODY_CHARS = 500;
const MAX_FRAME_CHARS = 4096;
const MAX_SOCKETS_PER_USER = 3;
const MAX_BLOCKS_PER_USER = 500;

const SEND_LIMIT = { max: 5, windowMs: 10_000 };
const FRAME_LIMIT = { max: 30, windowMs: 10_000 };

const CLOSE_BANNED = 4003;
const CLOSE_REPLACED = 4008;
const CLOSE_FLOOD = 4029;

export async function handleChatConnect(request, env, ctx) {
  if (!env.CAMPUS_ROOM || !env.FT_CLIENT_ID) {
    return json({ error: "chat_not_configured" }, 503);
  }
  if ((request.headers.get("Upgrade") || "").toLowerCase() !== "websocket") {
    return json({ error: "websocket_required" }, 426);
  }
  const token = bearerToken(request);
  if (!token) {
    return json({ error: "unauthorized" }, 401);
  }

  let identity;
  try {
    identity = await resolveIdentity(token, env, ctx);
  } catch (err) {
    console.error(JSON.stringify({ event: "chat_identity_failed", err: String(err) }));
    return json({ error: "upstream_unavailable" }, 502);
  }
  if (identity.error) {
    return json({ error: identity.error }, identity.status);
  }

  // Build fresh headers so the 42 token never reaches the room and identity cannot be spoofed.
  const headers = new Headers({
    Upgrade: "websocket",
    "X-Chat-Identity": encodeURIComponent(JSON.stringify(identity)),
  });
  return campusRoom(env, identity.campus_id).fetch(new Request("https://room/ws", { headers }));
}

export async function handleChatAdmin(request, url, env) {
  if (!env.CHAT_ADMIN_TOKEN || !env.CAMPUS_ROOM) {
    return json({ error: "not_found" }, 404);
  }
  if (!(await secretsEqual(bearerToken(request), env.CHAT_ADMIN_TOKEN))) {
    return json({ error: "unauthorized" }, 401);
  }

  if (request.method === "GET" && url.pathname === "/chat/admin/reports") {
    const campusID = positiveInt(url.searchParams.get("campus_id"));
    if (!campusID) return json({ error: "invalid_request" }, 400);
    return json({ reports: await campusRoom(env, campusID).listReports() }, 200);
  }

  if (request.method === "POST" && (url.pathname === "/chat/admin/ban" || url.pathname === "/chat/admin/unban")) {
    const body = await request.json().catch(() => null);
    const campusID = positiveInt(body?.campus_id);
    const userID = positiveInt(body?.user_id);
    if (!campusID || !userID) return json({ error: "invalid_request" }, 400);
    const room = campusRoom(env, campusID);
    if (url.pathname.endsWith("/unban")) {
      await room.unban(userID);
      return json({ ok: true }, 200);
    }
    const hours = Number(body.hours);
    if (!Number.isFinite(hours) || hours <= 0) return json({ error: "invalid_request" }, 400);
    await room.ban(userID, Date.now() + hours * 3_600_000);
    return json({ ok: true }, 200);
  }

  return json({ error: "not_found" }, 404);
}

function campusRoom(env, campusID) {
  return env.CAMPUS_ROOM.get(env.CAMPUS_ROOM.idFromName(`campus:${campusID}`));
}

// Resolves a 42 token to {user_id, login, campus_id, campus_name}. Results are cached briefly under
// a SHA-256 of the token, because reconnects would otherwise use up the app's 42 API rate limit.
async function resolveIdentity(token, env, ctx) {
  const cache = caches.default;
  const cacheKey = new Request(`https://chat-identity.internal/${await sha256Hex(token)}`);
  const cached = await cache.match(cacheKey);
  if (cached) return cached.json();

  const base = env.FT_API_BASE || DEFAULT_FT_API_BASE;
  const infoResp = await ftGet(`${base}/oauth/token/info`, token);
  if (infoResp.status === 401) return { error: "unauthorized", status: 401 };
  if (!infoResp.ok) throw new Error(`token info HTTP ${infoResp.status}`);
  const info = await infoResp.json();

  // Tokens issued to any other 42 app are refused; otherwise that app could post as its users.
  if (info?.application?.uid !== env.FT_CLIENT_ID) return { error: "wrong_app", status: 403 };
  if (!info.resource_owner_id) return { error: "unauthorized", status: 401 };

  const meResp = await ftGet(`${base}/v2/me`, token);
  if (meResp.status === 401) return { error: "unauthorized", status: 401 };
  if (!meResp.ok) throw new Error(`me HTTP ${meResp.status}`);
  const me = await meResp.json();

  const campuses = Array.isArray(me.campus) ? me.campus : [];
  const primaryID = (me.campus_users || []).find((cu) => cu.is_primary)?.campus_id;
  const campus = campuses.find((c) => c.id === primaryID) || campuses[0];
  if (!me.id || !me.login || !campus) return { error: "no_campus", status: 403 };

  const identity = {
    user_id: me.id,
    login: String(me.login).toLowerCase(),
    campus_id: campus.id,
    campus_name: String(campus.name || ""),
  };
  const ttl = Math.min(IDENTITY_TTL_SECONDS, Number(info.expires_in_seconds) || 0);
  if (ttl > 0) {
    ctx.waitUntil(
      cache.put(cacheKey, new Response(JSON.stringify(identity), {
        headers: { "Content-Type": "application/json", "Cache-Control": `max-age=${ttl}` },
      })),
    );
  }
  return identity;
}

function ftGet(url, token) {
  return fetch(url, {
    headers: {
      Authorization: `Bearer ${token}`,
      Accept: "application/json",
      "User-Agent": "42-cli-broker/1.1",
    },
    signal: AbortSignal.timeout(UPSTREAM_TIMEOUT_MS),
  });
}

export class CampusRoom extends DurableObject {
  constructor(ctx, env) {
    super(ctx, env);
    this.sql = ctx.storage.sql;
    this.retentionMs = (Number(env.CHAT_RETENTION_HOURS) || DEFAULT_RETENTION_HOURS) * 3_600_000;
    // In memory only: windows are seconds long, so losing them on hibernation is harmless.
    this.sendTimes = new Map();
    this.frameTimes = new Map();

    this.sql.exec(`
      CREATE TABLE IF NOT EXISTS messages (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        user_id INTEGER NOT NULL, login TEXT NOT NULL, body TEXT NOT NULL, ts INTEGER NOT NULL
      );
      CREATE INDEX IF NOT EXISTS messages_ts ON messages (ts);
      CREATE TABLE IF NOT EXISTS blocks (
        blocker_id INTEGER NOT NULL, blocked_id INTEGER NOT NULL, blocked_login TEXT NOT NULL,
        PRIMARY KEY (blocker_id, blocked_id)
      );
      CREATE INDEX IF NOT EXISTS blocks_blocked ON blocks (blocked_id);
      CREATE TABLE IF NOT EXISTS reports (
        message_id INTEGER NOT NULL, reporter_id INTEGER NOT NULL, reporter_login TEXT NOT NULL,
        author_id INTEGER NOT NULL, author_login TEXT NOT NULL, body TEXT NOT NULL, ts INTEGER NOT NULL,
        PRIMARY KEY (message_id, reporter_id)
      );
      CREATE TABLE IF NOT EXISTS bans (user_id INTEGER PRIMARY KEY, until INTEGER NOT NULL);
    `);
  }

  async fetch(request) {
    const id = JSON.parse(decodeURIComponent(request.headers.get("X-Chat-Identity")));
    const ban = this.sql.exec("SELECT until FROM bans WHERE user_id = ? AND until > ?", id.user_id, Date.now()).toArray()[0];
    if (ban) {
      return json({ error: "banned", until: ban.until }, 403);
    }

    const mine = this.socketsOf(id.user_id);
    mine.sort((a, b) => a.deserializeAttachment().since - b.deserializeAttachment().since);
    const { 0: client, 1: server } = new WebSocketPair();
    this.ctx.acceptWebSocket(server, [`user:${id.user_id}`]);
    server.serializeAttachment({ user_id: id.user_id, login: id.login, since: Date.now() });

    send(server, {
      type: "welcome",
      login: id.login,
      campus: id.campus_name,
      online: this.onlineLogins(),
      messages: this.historyFor(id.user_id),
      blocked: this.blockedLogins(id.user_id),
      retention_hours: this.retentionMs / 3_600_000,
      max_chars: MAX_BODY_CHARS,
    });
    if (mine.length === 0) {
      this.broadcast({ type: "join", login: id.login }, { exceptUser: id.user_id });
    }
    for (const old of mine.slice(0, Math.max(0, mine.length - MAX_SOCKETS_PER_USER + 1))) {
      closeQuietly(old, CLOSE_REPLACED, "replaced");
    }

    return new Response(null, { status: 101, webSocket: client });
  }

  async webSocketMessage(ws, raw) {
    const me = ws.deserializeAttachment();
    if (!allow(this.frameTimes, me.user_id, FRAME_LIMIT)) {
      closeQuietly(ws, CLOSE_FLOOD, "flood");
      return;
    }
    if (typeof raw !== "string" || raw.length > MAX_FRAME_CHARS) {
      send(ws, { type: "error", code: "invalid_frame" });
      return;
    }
    let msg;
    try {
      msg = JSON.parse(raw);
    } catch {
      msg = null;
    }

    switch (msg?.type) {
      case "send":
        return this.onSend(ws, me, msg);
      case "block":
      case "unblock":
        return this.onBlock(ws, me, msg);
      case "report":
        return this.onReport(ws, me, msg);
      default:
        send(ws, { type: "error", code: "invalid_frame" });
    }
  }

  async onSend(ws, me, msg) {
    const body = cleanBody(msg.body);
    if (!body) return send(ws, { type: "error", code: "empty" });
    if ([...body].length > MAX_BODY_CHARS) return send(ws, { type: "error", code: "too_long" });
    if (!allow(this.sendTimes, me.user_id, SEND_LIMIT)) return send(ws, { type: "error", code: "rate_limited" });

    const ts = Date.now();
    const { id } = this.sql
      .exec("INSERT INTO messages (user_id, login, body, ts) VALUES (?, ?, ?, ?) RETURNING id", me.user_id, me.login, body, ts)
      .one();
    const blockers = new Set(
      this.sql.exec("SELECT blocker_id FROM blocks WHERE blocked_id = ?", me.user_id).toArray().map((r) => r.blocker_id),
    );
    this.broadcast({ type: "message", message: { id, login: me.login, body, ts } }, { skipUsers: blockers });
    await this.scheduleCleanup();
  }

  onBlock(ws, me, msg) {
    const login = String(msg.login || "").trim().toLowerCase();
    if (msg.type === "unblock") {
      this.sql.exec("DELETE FROM blocks WHERE blocker_id = ? AND blocked_login = ?", me.user_id, login);
    } else {
      if (login === me.login) return send(ws, { type: "error", code: "self" });
      const target = this.findUser(login);
      if (!target) return send(ws, { type: "error", code: "unknown_user" });
      const { n } = this.sql.exec("SELECT COUNT(*) AS n FROM blocks WHERE blocker_id = ?", me.user_id).one();
      if (n >= MAX_BLOCKS_PER_USER) return send(ws, { type: "error", code: "too_many_blocks" });
      this.sql.exec("INSERT OR REPLACE INTO blocks VALUES (?, ?, ?)", me.user_id, target, login);
    }
    // Every open session of this user gets the refiltered history.
    const update = { type: "history", messages: this.historyFor(me.user_id), blocked: this.blockedLogins(me.user_id) };
    for (const s of this.socketsOf(me.user_id)) send(s, update);
    send(ws, { type: "ok", action: msg.type, login });
  }

  async onReport(ws, me, msg) {
    const row = this.sql
      .exec("SELECT id, user_id, login, body FROM messages WHERE id = ? AND ts > ?", Number(msg.message_id) || 0, Date.now() - this.retentionMs)
      .toArray()[0];
    if (!row) return send(ws, { type: "error", code: "unknown_message" });
    if (row.user_id === me.user_id) return send(ws, { type: "error", code: "self" });
    this.sql.exec(
      "INSERT OR IGNORE INTO reports VALUES (?, ?, ?, ?, ?, ?, ?)",
      row.id, me.user_id, me.login, row.user_id, row.login, row.body, Date.now(),
    );
    send(ws, { type: "ok", action: "report", login: row.login });
    await this.scheduleCleanup();
  }

  async webSocketClose(ws) {
    this.onGone(ws);
  }

  async webSocketError(ws) {
    this.onGone(ws);
  }

  onGone(ws) {
    const { user_id: userID, login } = ws.deserializeAttachment();
    if (this.socketsOf(userID).some((s) => s !== ws)) return;
    this.sendTimes.delete(userID);
    this.frameTimes.delete(userID);
    this.broadcast({ type: "leave", login }, { exceptUser: userID });
  }

  async alarm() {
    const now = Date.now();
    this.sql.exec("DELETE FROM messages WHERE ts <= ?", now - this.retentionMs);
    this.sql.exec("DELETE FROM reports WHERE ts <= ?", now - REPORT_RETENTION_MS);
    this.sql.exec("DELETE FROM bans WHERE until <= ?", now);
    await this.scheduleCleanup();
  }

  async scheduleCleanup() {
    if ((await this.ctx.storage.getAlarm()) !== null) return;
    const { m } = this.sql.exec("SELECT MIN(ts) AS m FROM messages").one();
    const { r } = this.sql.exec("SELECT MIN(ts) AS r FROM reports").one();
    const due = [];
    if (m !== null) due.push(m + this.retentionMs);
    if (r !== null) due.push(r + REPORT_RETENTION_MS);
    if (due.length) await this.ctx.storage.setAlarm(Math.min(...due));
  }

  // --- Moderation RPC, called only by handleChatAdmin ---

  listReports() {
    return this.sql.exec("SELECT * FROM reports WHERE ts > ? ORDER BY ts DESC LIMIT 200", Date.now() - REPORT_RETENTION_MS).toArray();
  }

  ban(userID, until) {
    this.sql.exec("INSERT OR REPLACE INTO bans VALUES (?, ?)", userID, until);
    this.sql.exec("DELETE FROM messages WHERE user_id = ?", userID);
    for (const s of this.socketsOf(userID)) closeQuietly(s, CLOSE_BANNED, "banned");
    for (const s of this.openSockets()) {
      const { user_id: viewer } = s.deserializeAttachment();
      send(s, { type: "history", messages: this.historyFor(viewer), blocked: this.blockedLogins(viewer) });
    }
  }

  unban(userID) {
    this.sql.exec("DELETE FROM bans WHERE user_id = ?", userID);
  }

  // --- Helpers ---

  historyFor(userID) {
    return this.sql
      .exec(
        `SELECT id, login, body, ts FROM messages
         WHERE ts > ? AND user_id NOT IN (SELECT blocked_id FROM blocks WHERE blocker_id = ?)
         ORDER BY id DESC LIMIT ?`,
        Date.now() - this.retentionMs, userID, HISTORY_LIMIT,
      )
      .toArray()
      .reverse();
  }

  blockedLogins(userID) {
    return this.sql.exec("SELECT blocked_login FROM blocks WHERE blocker_id = ? ORDER BY blocked_login", userID)
      .toArray().map((r) => r.blocked_login);
  }

  findUser(login) {
    for (const s of this.openSockets()) {
      const a = s.deserializeAttachment();
      if (a.login === login) return a.user_id;
    }
    return this.sql.exec("SELECT user_id FROM messages WHERE login = ? ORDER BY id DESC LIMIT 1", login).toArray()[0]?.user_id;
  }

  openSockets(tag) {
    return this.ctx.getWebSockets(tag).filter((s) => s.readyState === WebSocket.OPEN);
  }

  socketsOf(userID) {
    return this.openSockets(`user:${userID}`);
  }

  onlineLogins() {
    return [...new Set(this.openSockets().map((s) => s.deserializeAttachment().login))].sort();
  }

  broadcast(payload, { exceptUser = 0, skipUsers = new Set() } = {}) {
    const text = JSON.stringify(payload);
    for (const s of this.openSockets()) {
      const { user_id: userID } = s.deserializeAttachment();
      if (userID === exceptUser || skipUsers.has(userID)) continue;
      sendText(s, text);
    }
  }
}

// Drops control, bidi-override and other invisible format characters so a message cannot
// inject terminal escape sequences, and limits stacked combining marks.
export function cleanBody(input) {
  if (typeof input !== "string") return "";
  return input
    .toWellFormed()
    .normalize("NFC")
    .replace(/[\s\u2028\u2029]+/gu, " ")
    .replace(/\p{C}/gu, "")
    .replace(/(\p{M}{2})\p{M}+/gu, "$1")
    .trim();
}

function allow(times, key, { max, windowMs }) {
  const now = Date.now();
  const recent = (times.get(key) || []).filter((t) => now - t < windowMs);
  const ok = recent.length < max;
  if (ok) recent.push(now);
  times.set(key, recent);
  return ok;
}

function send(ws, payload) {
  sendText(ws, JSON.stringify(payload));
}

function sendText(ws, text) {
  try {
    ws.send(text);
  } catch {
    // The peer is already gone; its close event does the cleanup.
  }
}

function closeQuietly(ws, code, reason) {
  try {
    ws.close(code, reason);
  } catch {
    // Already closed.
  }
}

function bearerToken(request) {
  const header = (request.headers.get("Authorization") || "").trim();
  return header.startsWith("Bearer ") ? header.slice(7).trim() : "";
}

function positiveInt(v) {
  const n = Number(v);
  return Number.isSafeInteger(n) && n > 0 ? n : 0;
}

async function sha256(text) {
  return new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text)));
}

async function sha256Hex(text) {
  return [...(await sha256(text))].map((b) => b.toString(16).padStart(2, "0")).join("");
}

async function secretsEqual(a, b) {
  return crypto.subtle.timingSafeEqual(await sha256(a), await sha256(b));
}

function json(obj, status) {
  return new Response(JSON.stringify(obj), {
    status,
    headers: { "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store" },
  });
}

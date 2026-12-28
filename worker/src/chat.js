import { DurableObject } from "cloudflare:workers";

// Campus chat: one CampusRoom Durable Object per 42 campus, reached over a WebSocket.
// It holds the shared room, the project rooms and the direct messages of that campus.
// Identity and campus always come from 42 Intra (never from the client).

const DEFAULT_FT_API_BASE = "https://api.intra.42.fr";
const UPSTREAM_TIMEOUT_MS = 8000;
const IDENTITY_TTL_SECONDS = 300;

const DEFAULT_RETENTION_HOURS = 24;
const DEFAULT_DM_RETENTION_HOURS = 7 * 24;
const MEMBER_RETENTION_MS = 30 * 24 * 60 * 60 * 1000;
const REPORT_RETENTION_MS = 7 * 24 * 60 * 60 * 1000;
const HISTORY_LIMIT = 100;
const MAX_BODY_CHARS = 500;
const MAX_FRAME_CHARS = 4096;
const MAX_SOCKETS_PER_USER = 3;
const MAX_BLOCKS_PER_USER = 500;
const MAX_THREADS = 50;
const PREVIEW_CHARS = 120;
const MAX_PROJECTS = 60;
const ACTIVE_STATUSES = new Set(["in_progress", "searching_a_group", "creating_group", "waiting_for_correction"]);

const SEND_LIMIT = { max: 5, windowMs: 10_000 };
const FRAME_LIMIT = { max: 30, windowMs: 10_000 };

const CLOSE_LEFT = 4001;
const CLOSE_BANNED = 4003;
const CLOSE_REPLACED = 4008;
const CLOSE_FLOOD = 4029;

export async function handleChatConnect(request, env, ctx) {
  if (!env.CAMPUS_ROOM || !env.FT_CLIENT_ID) {
    return json({ error: "chat_not_configured" }, 503);
  }
  // Off switch: a Worker cannot be rolled back past the deploy that added this Durable Object.
  if (env.CHAT_DISABLED === "1" || env.CHAT_DISABLED === "true") {
    return json({ error: "chat_disabled" }, 503);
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
    projects: projectRooms(me.projects_users),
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

// The project rooms a user may enter: one per project they are or were registered for, current
// ones first. The classic and "42next" versions of a project share a room.
function projectRooms(projectsUsers) {
  const rooms = new Map();
  for (const pu of Array.isArray(projectsUsers) ? projectsUsers : []) {
    const slug = roomSlug(pu.project?.slug);
    if (!slug || pu.project.parent_id) continue;
    const active = ACTIVE_STATUSES.has(pu.status) || Boolean(rooms.get(slug)?.active);
    rooms.set(slug, { slug, name: cleanBody(pu.project.name).slice(0, 60) || slug, active });
  }
  return [...rooms.values()].sort((a, b) => Number(b.active) - Number(a.active)).slice(0, MAX_PROJECTS);
}

function roomSlug(v) {
  const slug = typeof v === "string" ? v.trim().toLowerCase().replace(/^(42cursus|42next|c-piscine)-/, "") : "";
  return /^[a-z0-9][a-z0-9_.-]{0,63}$/.test(slug) ? slug : "";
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
    this.dmRetentionMs = (Number(env.CHAT_DM_RETENTION_HOURS) || DEFAULT_DM_RETENTION_HOURS) * 3_600_000;
    // In memory only: windows are seconds long, so losing them on hibernation is harmless.
    this.sendTimes = new Map();
    this.frameTimes = new Map();

    this.sql.exec(`
      CREATE TABLE IF NOT EXISTS messages (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        user_id INTEGER NOT NULL, login TEXT NOT NULL, body TEXT NOT NULL, ts INTEGER NOT NULL,
        to_id INTEGER, to_login TEXT,  -- set for direct messages only
        room TEXT NOT NULL DEFAULT ''  -- project slug, or '' for the campus room and direct messages
      );
      CREATE INDEX IF NOT EXISTS messages_room ON messages (room, id);
      -- Project rooms each member may enter, refreshed from 42 on every connect.
      CREATE TABLE IF NOT EXISTS projects (
        user_id INTEGER NOT NULL, slug TEXT NOT NULL, name TEXT NOT NULL, active INTEGER NOT NULL,
        joined INTEGER NOT NULL DEFAULT 0, last_read INTEGER NOT NULL DEFAULT 0,
        PRIMARY KEY (user_id, slug)
      );
      CREATE INDEX IF NOT EXISTS projects_slug ON projects (slug, joined);
      CREATE INDEX IF NOT EXISTS messages_from_to ON messages (user_id, to_id);
      CREATE INDEX IF NOT EXISTS messages_to_from ON messages (to_id, user_id);
      -- People who joined the chat and have not left; only they can receive direct messages.
      CREATE TABLE IF NOT EXISTS members (
        user_id INTEGER PRIMARY KEY, login TEXT NOT NULL UNIQUE, last_seen INTEGER NOT NULL,
        campus_read INTEGER NOT NULL DEFAULT 0 -- last campus room message seen
      );
      CREATE TABLE IF NOT EXISTS dm_reads (
        user_id INTEGER NOT NULL, peer_id INTEGER NOT NULL, last_id INTEGER NOT NULL,
        PRIMARY KEY (user_id, peer_id)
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
        is_dm INTEGER NOT NULL, room TEXT NOT NULL,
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
    // Someone joining for the first time starts with nothing unread.
    this.sql.exec(
      `INSERT OR REPLACE INTO members (user_id, login, last_seen, campus_read) VALUES (?1, ?2, ?3, COALESCE(
         (SELECT campus_read FROM members WHERE user_id = ?1),
         (SELECT MAX(id) FROM messages WHERE to_id IS NULL AND room = ''), 0))`,
      id.user_id, id.login, Date.now(),
    );
    this.syncProjects(id.user_id, id.projects || []);
    await this.scheduleCleanup();

    const { 0: client, 1: server } = new WebSocketPair();
    this.ctx.acceptWebSocket(server, [`user:${id.user_id}`]);
    server.serializeAttachment({ user_id: id.user_id, login: id.login, since: Date.now() });

    send(server, {
      type: "welcome",
      login: id.login,
      campus: id.campus_name,
      online: this.onlineLogins(),
      messages: this.historyFor(id.user_id),
      campus_read: this.campusRead(id.user_id),
      blocked: this.blockedLogins(id.user_id),
      threads: this.threadsFor(id.user_id),
      rooms: this.roomsFor(id.user_id, id.login),
      retention_hours: this.retentionMs / 3_600_000,
      dm_retention_hours: this.dmRetentionMs / 3_600_000,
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
      case "dm":
        return this.onSend(ws, me, msg);
      case "join":
        return this.onJoinRoom(ws, me, msg);
      case "part":
        return this.onPartRoom(ws, me, msg);
      case "open":
        return this.onOpen(ws, me, msg);
      case "read":
        if (msg.room) return this.onReadRoom(me, msg);
        return msg.login ? this.onRead(me, msg) : this.onReadCampus(me, msg);
      case "leave":
        return this.onLeave(me);
      case "block":
      case "unblock":
        return this.onBlock(ws, me, msg);
      case "delete":
        return this.onDelete(ws, me, msg);
      case "report":
        return this.onReport(ws, me, msg);
      default:
        send(ws, { type: "error", code: "invalid_frame" });
    }
  }

  async onSend(ws, me, msg) {
    const room = msg.type === "send" && msg.room ? roomSlug(msg.room) : "";
    // Echoed in errors so the client can put refused text back where it was written.
    const target = msg.type === "dm" ? { login: normalizeLogin(msg.login) } : room ? { room } : {};
    const body = cleanBody(msg.body);
    if (!body) return send(ws, { type: "error", code: "empty" });
    if ([...body].length > MAX_BODY_CHARS) return send(ws, { type: "error", code: "too_long", ...target });

    let to = null;
    if (msg.type === "dm") {
      const login = normalizeLogin(msg.login);
      if (login === me.login) return send(ws, { type: "error", code: "self", login });
      const id = this.memberID(login);
      if (!id) return send(ws, { type: "error", code: "not_member", login });
      if (this.hasBlocked(me.user_id, id)) return send(ws, { type: "error", code: "you_blocked", login });
      to = { id, login };
    }
    if (msg.room && msg.type === "send" && !this.inRoom(me.user_id, room)) {
      return send(ws, { type: "error", code: "not_in_room", room });
    }
    if (!allow(this.sendTimes, me.user_id, SEND_LIMIT)) return send(ws, { type: "error", code: "rate_limited", ...target });

    const ts = Date.now();
    const { id } = this.sql
      .exec("INSERT INTO messages (user_id, login, body, ts, to_id, to_login, room) VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id", me.user_id, me.login, body, ts, to?.id ?? null, to?.login ?? null, room)
      .one();
    if (to) {
      // A blocked sender gets the same echo as anyone else, so blocks are not revealed.
      const event = { type: "dm", message: { id, login: me.login, to: to.login, body, ts } };
      for (const s of this.socketsOf(me.user_id)) send(s, event);
      if (!this.hasBlocked(to.id, me.user_id)) {
        for (const s of this.socketsOf(to.id)) send(s, event);
      }
      return this.scheduleCleanup();
    }
    const blockers = new Set(
      this.sql.exec("SELECT blocker_id FROM blocks WHERE blocked_id = ?", me.user_id).toArray().map((r) => r.blocker_id),
    );
    if (room) {
      const event = { type: "message", message: { id, login: me.login, body, ts, room } };
      for (const userID of this.roomMemberIDs(room)) {
        if (!blockers.has(userID)) for (const s of this.socketsOf(userID)) send(s, event);
      }
    } else {
      this.broadcast({ type: "message", message: { id, login: me.login, body, ts } }, { skipUsers: blockers });
    }
    await this.scheduleCleanup();
  }

  // Joins a project room (or reopens it) and returns its history.
  onJoinRoom(ws, me, msg) {
    const room = roomSlug(msg.room);
    const row = this.sql.exec("SELECT joined FROM projects WHERE user_id = ? AND slug = ?", me.user_id, room).toArray()[0];
    if (!row) return send(ws, { type: "error", code: "not_registered", room });
    if (!row.joined) {
      this.sql.exec("UPDATE projects SET joined = 1 WHERE user_id = ? AND slug = ?", me.user_id, room);
      this.sendRooms(me);
      this.sendRoomMembers(room);
    }
    send(ws, { type: "room", room, messages: this.historyFor(me.user_id, room), members: this.roomMembers(room) });
  }

  onPartRoom(ws, me, msg) {
    const room = roomSlug(msg.room);
    if (!this.inRoom(me.user_id, room)) return send(ws, { type: "error", code: "not_in_room", room });
    this.sql.exec("UPDATE projects SET joined = 0 WHERE user_id = ? AND slug = ?", me.user_id, room);
    this.sendRooms(me);
    this.sendRoomMembers(room);
  }

  onReadRoom(me, msg) {
    const room = roomSlug(msg.room);
    const { id } = this.sql.exec("SELECT MAX(id) AS id FROM messages WHERE room = ? AND id <= ?", room, Number(msg.message_id) || 0).one();
    if (!room || id === null) return;
    this.sql.exec("UPDATE projects SET last_read = MAX(last_read, ?) WHERE user_id = ? AND slug = ?", id, me.user_id, room);
    for (const s of this.socketsOf(me.user_id)) send(s, { type: "read", room });
  }

  onReadCampus(me, msg) {
    const { id } = this.sql
      .exec("SELECT MAX(id) AS id FROM messages WHERE to_id IS NULL AND room = '' AND id <= ?", Number(msg.message_id) || 0)
      .one();
    if (id === null) return;
    this.sql.exec("UPDATE members SET campus_read = MAX(campus_read, ?) WHERE user_id = ?", id, me.user_id);
    for (const s of this.socketsOf(me.user_id)) send(s, { type: "read", id });
  }

  campusRead(userID) {
    return this.sql.exec("SELECT campus_read FROM members WHERE user_id = ?", userID).toArray()[0]?.campus_read ?? 0;
  }

  sendRooms(me) {
    const event = { type: "rooms", rooms: this.roomsFor(me.user_id, me.login) };
    for (const s of this.socketsOf(me.user_id)) send(s, event);
  }

  sendRoomMembers(room) {
    const event = { type: "room_members", room, members: this.roomMembers(room) };
    for (const userID of this.roomMemberIDs(room)) {
      for (const s of this.socketsOf(userID)) send(s, event);
    }
  }

  onOpen(ws, me, msg) {
    const login = normalizeLogin(msg.login);
    const peer = login === me.login ? 0 : this.findUser(login, me.user_id);
    send(ws, {
      type: "thread",
      login,
      member: Boolean(peer && this.memberID(login)),
      messages: peer && !this.hasBlocked(me.user_id, peer) ? this.threadMessages(me.user_id, peer) : [],
    });
  }

  onRead(me, msg) {
    const login = normalizeLogin(msg.login);
    const peer = this.findUser(login, me.user_id);
    if (!peer) return;
    // Only a message that peer really sent can be marked, so a client cannot mark future ones read.
    const row = this.sql
      .exec("SELECT MAX(id) AS id FROM messages WHERE to_id = ? AND user_id = ? AND id <= ?", me.user_id, peer, Number(msg.message_id) || 0)
      .one();
    if (row.id === null) return;
    this.sql.exec(
      "INSERT INTO dm_reads VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET last_id = MAX(last_id, excluded.last_id)",
      me.user_id, peer, row.id,
    );
    for (const s of this.socketsOf(me.user_id)) send(s, { type: "read", login });
  }

  // Leaving removes the member, so nobody can start or continue a direct conversation with them.
  onLeave(me) {
    const rooms = this.sql.exec("SELECT slug FROM projects WHERE user_id = ? AND joined = 1", me.user_id).toArray();
    this.sql.exec("DELETE FROM members WHERE user_id = ?", me.user_id);
    this.sql.exec("DELETE FROM projects WHERE user_id = ?", me.user_id);
    for (const { slug } of rooms) this.sendRoomMembers(slug);
    for (const s of this.socketsOf(me.user_id)) closeQuietly(s, CLOSE_LEFT, "left");
  }

  onBlock(ws, me, msg) {
    const login = normalizeLogin(msg.login);
    if (msg.type === "unblock") {
      this.sql.exec("DELETE FROM blocks WHERE blocker_id = ? AND blocked_login = ?", me.user_id, login);
    } else {
      if (login === me.login) return send(ws, { type: "error", code: "self" });
      const target = this.findUser(login, me.user_id);
      if (!target) return send(ws, { type: "error", code: "unknown_user" });
      const { n } = this.sql.exec("SELECT COUNT(*) AS n FROM blocks WHERE blocker_id = ?", me.user_id).one();
      if (n >= MAX_BLOCKS_PER_USER) return send(ws, { type: "error", code: "too_many_blocks" });
      this.sql.exec("INSERT OR REPLACE INTO blocks VALUES (?, ?, ?)", me.user_id, target, login);
    }
    // Every open session of this user gets the refiltered history.
    const update = this.historyEvent(me);
    for (const s of this.socketsOf(me.user_id)) send(s, update);
    send(ws, { type: "ok", action: msg.type, login });
  }

  // Removes one of the caller's own messages for everyone. Reports already filed keep their copy.
  onDelete(ws, me, msg) {
    const row = this.sql
      .exec("DELETE FROM messages WHERE id = ? AND user_id = ? RETURNING id, to_id, room", Number(msg.message_id) || 0, me.user_id)
      .toArray()[0];
    if (!row) return send(ws, { type: "error", code: "unknown_message" });
    if (row.room) {
      for (const userID of this.roomMemberIDs(row.room)) {
        for (const s of this.socketsOf(userID)) {
          const { login } = s.deserializeAttachment();
          send(s, { type: "deleted", id: row.id, rooms: this.roomsFor(userID, login) });
        }
      }
    } else if (row.to_id === null) {
      this.broadcast({ type: "deleted", id: row.id });
    } else {
      for (const userID of [me.user_id, row.to_id]) {
        if (userID === row.to_id && this.hasBlocked(userID, me.user_id)) continue;
        const event = { type: "deleted", id: row.id, threads: this.threadsFor(userID) };
        for (const s of this.socketsOf(userID)) send(s, event);
      }
    }
    send(ws, { type: "ok", action: "delete" });
  }

  async onReport(ws, me, msg) {
    const row = this.sql
      .exec(
        `SELECT id, user_id, login, body, to_id, room FROM messages WHERE id = ?
         AND ((to_id IS NULL AND room = '' AND ts > ?) OR ((to_id = ? OR user_id = ? OR room <> '') AND ts > ?))`,
        Number(msg.message_id) || 0, Date.now() - this.retentionMs, me.user_id, me.user_id, Date.now() - this.dmRetentionMs,
      )
      .toArray()
      .filter((r) => !r.room || this.inRoom(me.user_id, r.room))[0];
    if (!row) return send(ws, { type: "error", code: "unknown_message" });
    if (row.user_id === me.user_id) return send(ws, { type: "error", code: "self" });
    this.sql.exec(
      "INSERT OR IGNORE INTO reports VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
      row.id, me.user_id, me.login, row.user_id, row.login, row.body, Date.now(), row.to_id === null ? 0 : 1, row.room,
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
    this.sql.exec("DELETE FROM messages WHERE to_id IS NULL AND room = '' AND ts <= ?", now - this.retentionMs);
    this.sql.exec("DELETE FROM messages WHERE (to_id IS NOT NULL OR room <> '') AND ts <= ?", now - this.dmRetentionMs);
    this.sql.exec("DELETE FROM dm_reads WHERE last_id < (SELECT COALESCE(MIN(id), 9e15) FROM messages)");
    for (const s of this.openSockets()) {
      this.sql.exec("UPDATE members SET last_seen = ? WHERE user_id = ?", now, s.deserializeAttachment().user_id);
    }
    this.sql.exec("DELETE FROM members WHERE last_seen <= ?", now - MEMBER_RETENTION_MS);
    this.sql.exec("DELETE FROM projects WHERE user_id NOT IN (SELECT user_id FROM members)");
    this.sql.exec("DELETE FROM reports WHERE ts <= ?", now - REPORT_RETENTION_MS);
    this.sql.exec("DELETE FROM bans WHERE until <= ?", now);
    await this.scheduleCleanup();
  }

  async scheduleCleanup() {
    const oldest = this.sql.exec(`SELECT
      (SELECT MIN(ts) FROM messages WHERE to_id IS NULL AND room = '') AS campus,
      (SELECT MIN(ts) FROM messages WHERE to_id IS NOT NULL OR room <> '') AS lasting,
      (SELECT MIN(ts) FROM reports) AS report,
      (SELECT MIN(last_seen) FROM members) AS member,
      (SELECT MIN(until) FROM bans) AS ban`).one();
    const due = [];
    if (oldest.campus !== null) due.push(oldest.campus + this.retentionMs);
    if (oldest.lasting !== null) due.push(oldest.lasting + this.dmRetentionMs);
    if (oldest.report !== null) due.push(oldest.report + REPORT_RETENTION_MS);
    if (oldest.member !== null) due.push(oldest.member + MEMBER_RETENTION_MS);
    if (oldest.ban !== null) due.push(oldest.ban);
    if (!due.length) return;
    // An alarm may already be set for something that expires later; the earliest one wins.
    const next = Math.min(...due);
    const current = await this.ctx.storage.getAlarm();
    if (current === null || next < current) await this.ctx.storage.setAlarm(next);
  }

  // --- Moderation RPC, called only by handleChatAdmin ---

  listReports() {
    return this.sql.exec("SELECT * FROM reports WHERE ts > ? ORDER BY ts DESC LIMIT 200", Date.now() - REPORT_RETENTION_MS).toArray();
  }

  async ban(userID, until) {
    this.sql.exec("INSERT OR REPLACE INTO bans VALUES (?, ?)", userID, until);
    this.sql.exec("DELETE FROM messages WHERE user_id = ?", userID);
    for (const s of this.socketsOf(userID)) closeQuietly(s, CLOSE_BANNED, "banned");
    for (const s of this.openSockets()) send(s, this.historyEvent(s.deserializeAttachment()));
    await this.scheduleCleanup();
  }

  unban(userID) {
    this.sql.exec("DELETE FROM bans WHERE user_id = ?", userID);
  }

  // --- Helpers ---

  historyEvent({ user_id: userID, login }) {
    return {
      type: "history",
      messages: this.historyFor(userID),
      campus_read: this.campusRead(userID),
      blocked: this.blockedLogins(userID),
      threads: this.threadsFor(userID),
      rooms: this.roomsFor(userID, login),
    };
  }

  syncProjects(userID, projects) {
    const known = new Set(projects.map((p) => p.slug));
    for (const { slug } of this.sql.exec("SELECT slug FROM projects WHERE user_id = ?", userID).toArray()) {
      if (!known.has(slug)) this.sql.exec("DELETE FROM projects WHERE user_id = ? AND slug = ?", userID, slug);
    }
    for (const p of projects) {
      this.sql.exec(
        `INSERT INTO projects (user_id, slug, name, active) VALUES (?, ?, ?, ?)
         ON CONFLICT DO UPDATE SET name = excluded.name, active = excluded.active`,
        userID, p.slug, p.name, p.active ? 1 : 0,
      );
    }
  }

  // Lists the rooms a user may enter, with unread and mention state for the joined ones.
  roomsFor(userID, login) {
    // Only syntax characters may be escaped in a "u" pattern; an escaped "-" would throw.
    const mention = new RegExp(`(?<![\\p{L}\\p{N}_-])@${login.replace(/[\\^$.*+?()[\]{}|/]/g, "\\$&")}(?![\\p{L}\\p{N}_-])`, "iu");
    return this.sql
      .exec("SELECT slug, name, active, joined, last_read FROM projects WHERE user_id = ? ORDER BY active DESC, slug", userID)
      .toArray()
      .map((r) => {
        const unread = !r.joined ? [] : this.sql
          .exec(
            `SELECT body FROM messages WHERE room = ? AND id > ? AND ts > ? AND user_id <> ?
             AND user_id NOT IN (SELECT blocked_id FROM blocks WHERE blocker_id = ?) ORDER BY id DESC LIMIT ?`,
            r.slug, r.last_read, Date.now() - this.dmRetentionMs, userID, userID, HISTORY_LIMIT,
          )
          .toArray();
        return {
          slug: r.slug,
          name: r.name,
          active: r.active === 1,
          joined: r.joined === 1,
          unread: unread.length,
          last: r.joined ? this.lastInRoom(userID, r.slug) : undefined,
          mentioned: unread.some((m) => mention.test(m.body)),
        };
      });
  }

  inRoom(userID, room) {
    return this.sql.exec("SELECT 1 FROM projects WHERE user_id = ? AND slug = ? AND joined = 1", userID, room).toArray().length > 0;
  }

  roomMemberIDs(room) {
    return this.sql.exec("SELECT user_id FROM projects WHERE slug = ? AND joined = 1", room).toArray().map((r) => r.user_id);
  }

  roomMembers(room) {
    return this.sql
      .exec("SELECT m.login FROM projects p JOIN members m USING (user_id) WHERE p.slug = ? AND p.joined = 1 ORDER BY m.login", room)
      .toArray().map((r) => r.login);
  }

  lastInRoom(userID, room) {
    return this.sql
      .exec(
        `SELECT id, login, substr(body, 1, ?) AS body, ts FROM messages WHERE room = ? AND ts > ?
         AND user_id NOT IN (SELECT blocked_id FROM blocks WHERE blocker_id = ?) ORDER BY id DESC LIMIT 1`,
        PREVIEW_CHARS, room, Date.now() - this.dmRetentionMs, userID,
      )
      .toArray()[0];
  }

  // Lists a user's conversations with their latest message, newest first.
  threadsFor(userID) {
    return this.sql
      .exec(
        // SQLite takes the plain columns from the row that holds MAX(id).
        `SELECT login, MAX(id) AS id, author, substr(body, 1, ?4) AS body, ts, SUM(unread) AS unread FROM (
           SELECT to_id AS peer, to_login AS login, id, login AS author, body, ts, 0 AS unread
           FROM messages WHERE user_id = ?1 AND to_id IS NOT NULL
           UNION ALL
           SELECT m.user_id, m.login, m.id, m.login, m.body, m.ts, m.id > COALESCE(r.last_id, 0) FROM messages m
           LEFT JOIN dm_reads r ON r.user_id = ?1 AND r.peer_id = m.user_id WHERE m.to_id = ?1
         ) WHERE ts > ?2 AND peer NOT IN (SELECT blocked_id FROM blocks WHERE blocker_id = ?1)
         GROUP BY peer ORDER BY 2 DESC LIMIT ?3`,
        userID, Date.now() - this.dmRetentionMs, MAX_THREADS, PREVIEW_CHARS,
      )
      .toArray()
      .map((t) => ({ login: t.login, unread: t.unread, last: { id: t.id, login: t.author, body: t.body, ts: t.ts } }));
  }

  threadMessages(userID, peerID) {
    return this.sql
      .exec(
        `SELECT id, login, to_login AS "to", body, ts FROM messages
         WHERE ts > ?3 AND ((user_id = ?1 AND to_id = ?2) OR (user_id = ?2 AND to_id = ?1))
         ORDER BY id DESC LIMIT ?4`,
        userID, peerID, Date.now() - this.dmRetentionMs, HISTORY_LIMIT,
      )
      .toArray()
      .reverse();
  }

  memberID(login) {
    return this.sql.exec("SELECT user_id FROM members WHERE login = ?", login).toArray()[0]?.user_id;
  }

  hasBlocked(blockerID, blockedID) {
    return this.sql.exec("SELECT 1 FROM blocks WHERE blocker_id = ? AND blocked_id = ?", blockerID, blockedID).toArray().length > 0;
  }

  historyFor(userID, room = "") {
    return this.sql
      .exec(
        `SELECT id, login, body, ts, room FROM messages
         WHERE to_id IS NULL AND room = ? AND ts > ? AND user_id NOT IN (SELECT blocked_id FROM blocks WHERE blocker_id = ?)
         ORDER BY id DESC LIMIT ?`,
        room, Date.now() - (room ? this.dmRetentionMs : this.retentionMs), userID, HISTORY_LIMIT,
      )
      .toArray()
      .reverse();
  }

  blockedLogins(userID) {
    return this.sql.exec("SELECT blocked_login FROM blocks WHERE blocker_id = ? ORDER BY blocked_login", userID)
      .toArray().map((r) => r.blocked_login);
  }

  // Resolves a login to a member, or to someone who left but whose messages viewerID can still see.
  findUser(login, viewerID) {
    return this.memberID(login) ?? this.sql
      .exec(
        `SELECT user_id AS id FROM messages WHERE login = ?1 AND (to_id IS NULL OR to_id = ?2)
         UNION ALL SELECT to_id FROM messages WHERE to_login = ?1 AND user_id = ?2 LIMIT 1`,
        login, viewerID,
      )
      .toArray()[0]?.id;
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

function normalizeLogin(v) {
  return typeof v === "string" ? v.trim().toLowerCase() : "";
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

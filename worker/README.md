# 42-cli Auth Broker, Edge Cache & Campus Chat Worker

A lightweight Cloudflare Worker that powers one-click `intra auth login` (so students do not need to create their own 42 OAuth App) and edge-caches shared campus/project GET responses to drastically reduce 42 API rate-limit usage. It also hosts the campus chat rooms, the only part that stores data.

## Privacy & Security
- **Stateless OAuth broker:** Never stores or logs user tokens. Tokens are delivered directly to the student's local CLI via an auto-submitting `POST` form to `127.0.0.1`.
- **Private data stays direct:** Personal endpoints (`/v2/me`, `/v2/me/slots`, `/v2/me/scale_teams`) and all mutations (`POST`/`PATCH`/`DELETE`) bypass this Worker completely.
- **Shared edge cache allowlist:** Only public campus/project `GET` endpoints (`/v2/campus/:id/locations`, `/v2/projects/:id/projects_users`, `/v2/campus/:id/events`, `/v2/projects/:id`, `/v2/cursus/:id/projects`, `/v2/project_data`) are cached in `caches.default`.

## Campus Chat
`GET /chat/campus` upgrades to a WebSocket and joins the caller to the room of their primary campus (one SQLite-backed `CampusRoom` Durable Object per campus). The same connection and object carry direct messages between members of that campus.

- **Identity:** the caller's 42 token is checked against `/oauth/token/info` and `/v2/me`. Only tokens issued to this Worker's own `FT_CLIENT_ID` are accepted. The token is never stored; the resolved identity (user id, login, campus, projects) is cached for up to 5 minutes under the token's SHA-256.
- **Direct messages:** only people who joined the chat, and have not left, can receive them. Messages wait for offline members. A blocked sender is not told about the block.
- **Project rooms:** each project has a room per campus, open to students who are or were registered for it according to `/v2/me`. The classic and `42next` versions share one room. Access is refreshed on connect, so a new registration can take up to 5 minutes and a reconnect to show up.
- **Stored data:** campus room messages for 24 hours; project room and direct messages for 7 days; the member list (user id, login, last seen, last campus message read, and up to 60 42 projects) until someone leaves, or 30 days after they were last seen; reports, including a copy of the message, for 7 days; block lists until unblocked; bans until they expire. Messages, including direct ones, are **not** end-to-end encrypted, so whoever operates the Worker can read them.
- **Deleting:** authors can delete their own messages for everyone at any time. A report filed before that keeps its copy; a deleted message can no longer be reported.
- **Limits:** 500 characters per message, 5 messages per 10 seconds, 3 sessions per user.

### Moderation
Set a secret with `npx wrangler secret put CHAT_ADMIN_TOKEN`; without it these endpoints return 404. Send it as `Authorization: Bearer <token>`.

| Request | Effect |
| :--- | :--- |
| `GET /chat/admin/reports?campus_id=50` | List reports, with the author's `author_id` and whether it was a direct message (`is_dm`) |
| `POST /chat/admin/ban` `{"campus_id":50,"user_id":1,"hours":24}` | Disconnect the user, delete their messages, refuse reconnects |
| `POST /chat/admin/unban` `{"campus_id":50,"user_id":1}` | Lift a ban |

### Local testing
```bash
node --test test/chat.test.mjs   # starts wrangler dev and a mock 42 API by itself
```

## Deploy (3 Steps)

1. Create a 42 OAuth Application at https://profile.intra.42.fr/oauth/applications with Redirect URI:
   ```text
   https://42-cli-broker.<your-subdomain>.workers.dev/auth/callback
   ```
2. Set the Cloudflare Worker secrets (never committed to git):
   ```bash
   cd worker
   npx wrangler secret put FT_CLIENT_ID
   npx wrangler secret put FT_CLIENT_SECRET
   ```
3. Deploy:
   ```bash
   npx wrangler deploy
   ```

When 42 Intra rotates your app's monthly Client Secret, only update it once with `npx wrangler secret put FT_CLIENT_SECRET`.

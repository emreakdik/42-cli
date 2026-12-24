# 42-cli Auth Broker & Edge Cache Worker

A lightweight, stateless Cloudflare Worker that powers one-click `intra auth login` (so students do not need to create their own 42 OAuth App) and edge-caches shared campus/project GET responses to drastically reduce 42 API rate-limit usage.

## Privacy & Security
- **Stateless OAuth broker:** Never stores or logs user tokens (the edge cache remembers only a SHA-256 hash of a working token, for at most 5 minutes). Tokens are delivered directly to the student's local CLI via an auto-submitting `POST` form to `127.0.0.1`.
- **Private data stays direct:** Personal endpoints (`/v2/me`, `/v2/me/slots`, `/v2/me/scale_teams`) and all mutations (`POST`/`PATCH`/`DELETE`) bypass this Worker completely.
- **Shared edge cache allowlist:** Only public campus/project `GET` endpoints (`/v2/campus/:id/locations`, `/v2/projects/:id/projects_users`, `/v2/campus/:id/events`, `/v2/projects/:id`, `/v2/cursus/:id/projects`, `/v2/project_data`) are cached in `caches.default`. Cached data is only returned for a token that 42 confirmed (`/oauth/token/info`).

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

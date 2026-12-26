// Minimal 42 API stand-in for local chat testing. Tokens look like "<login>:<user id>:<campus id>[:<app uid>]".
import { createServer } from "node:http";

export const APP_UID = "local-app";

export function startMock42(port = 0) {
  const server = createServer((req, res) => {
    const token = (req.headers.authorization || "").replace(/^Bearer /, "");
    const [login, id, campusID, uid = APP_UID] = token.split(":");
    const reply = (status, body) => {
      res.writeHead(status, { "Content-Type": "application/json" });
      res.end(JSON.stringify(body));
    };
    if (!campusID) return reply(401, { error: "invalid_token" });
    if (req.url === "/oauth/token/info") {
      return reply(200, { resource_owner_id: Number(id), expires_in_seconds: 7200, application: { uid } });
    }
    if (req.url === "/v2/me") {
      return reply(200, {
        id: Number(id),
        login,
        campus: [{ id: 999, name: "Old" }, { id: Number(campusID), name: `Campus ${campusID}` }],
        campus_users: [{ campus_id: 999, is_primary: false }, { campus_id: Number(campusID), is_primary: true }],
      });
    }
    return reply(200, []);
  });
  return new Promise((resolve) => server.listen(port, "127.0.0.1", () => resolve(server)));
}

if (process.argv[1] && import.meta.url.endsWith(process.argv[1].split("/").pop())) {
  const server = await startMock42(Number(process.argv[2]) || 8942);
  console.log(`mock 42 API on http://127.0.0.1:${server.address().port}`);
}

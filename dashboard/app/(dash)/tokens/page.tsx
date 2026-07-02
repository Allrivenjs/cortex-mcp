import { coreFetch } from "@/lib/api";
import type { APIKey, Team } from "@/lib/types";
import CreateTokenForm from "./create-token-form";
import { revokeToken } from "./actions";

export default async function TokensPage() {
  const [{ tokens }, { teams }] = await Promise.all([
    coreFetch<{ tokens: APIKey[] }>("/admin/api/tokens"),
    coreFetch<{ teams: Team[] }>("/admin/api/teams"),
  ]);

  return (
    <div>
      <h1>Tokens</h1>

      <div className="card">
        <h2>New token</h2>
        <CreateTokenForm teams={teams} />
      </div>

      <div className="card">
        <h2>All tokens</h2>
        <table>
          <thead><tr><th>ID</th><th>Scope</th><th>Role</th><th>Label</th><th>Status</th><th>Last used</th><th></th></tr></thead>
          <tbody>
            {tokens.length === 0 && <tr><td colSpan={7} className="muted">No tokens yet.</td></tr>}
            {tokens.map((t) => {
              const revoked = !!t.revoked_at;
              return (
                <tr key={t.id}>
                  <td className="mono">{t.id.slice(0, 8)}</td>
                  <td>{t.team ? `team: ${t.team}` : "org-wide"}</td>
                  <td><span className="badge">{t.role}</span></td>
                  <td className="muted">{t.label || "—"}</td>
                  <td><span className={`badge ${revoked ? "danger" : "ok"}`}>{revoked ? "revoked" : "active"}</span></td>
                  <td className="muted">{t.last_used_at ? new Date(t.last_used_at).toLocaleString() : "never"}</td>
                  <td>
                    {!revoked && (
                      <form action={revokeToken}>
                        <input type="hidden" name="id" value={t.id} />
                        <button type="submit" className="danger" style={{ padding: "3px 10px" }}>Revoke</button>
                      </form>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}

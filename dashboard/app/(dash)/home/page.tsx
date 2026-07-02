import { coreFetch } from "@/lib/api";
import type { ProjectSummary, Team, User, APIKey } from "@/lib/types";

// This is a placeholder overview for Fase B. Fase C replaces it with real
// "stacks" panels (commits today, top projects, live feed, leak alerts).
export default async function HomePage() {
  const [{ projects }, { teams }, { users }, { tokens }] = await Promise.all([
    coreFetch<{ projects: ProjectSummary[] }>("/admin/api/projects"),
    coreFetch<{ teams: Team[] }>("/admin/api/teams"),
    coreFetch<{ users: User[] }>("/admin/api/users").catch(() => ({ users: [] as User[] })),
    coreFetch<{ tokens: APIKey[] }>("/admin/api/tokens").catch(() => ({ tokens: [] as APIKey[] })),
  ]);

  const activeTokens = tokens.filter((t) => !t.revoked_at).length;

  return (
    <div>
      <h1>Overview</h1>
      <div className="grid">
        <div className="stat"><div className="n">{projects.length}</div><div className="label">Projects</div></div>
        <div className="stat"><div className="n">{teams.length}</div><div className="label">Teams</div></div>
        <div className="stat"><div className="n">{users.length}</div><div className="label">Users</div></div>
        <div className="stat"><div className="n">{activeTokens}</div><div className="label">Active tokens</div></div>
      </div>

      <div className="card">
        <h2>Most recently active projects</h2>
        {projects.length === 0 ? (
          <p className="muted">No projects yet — register a change from an agent to see it here.</p>
        ) : (
          <table>
            <thead><tr><th>Project</th><th>Commits</th><th>Last activity</th></tr></thead>
            <tbody>
              {projects.slice(0, 8).map((p) => (
                <tr key={p.name}>
                  <td><a href={`/projects/${encodeURIComponent(p.name)}`}>{p.name}</a></td>
                  <td>{p.commit_count}</td>
                  <td className="muted">{p.last_activity ? new Date(p.last_activity).toLocaleString() : "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      <p className="muted">Stacks (daily counters, live feed, leak alerts) land in the next phase.</p>
    </div>
  );
}

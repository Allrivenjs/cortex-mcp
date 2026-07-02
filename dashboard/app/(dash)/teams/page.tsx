import { coreFetch } from "@/lib/api";
import type { Team, TeamMember } from "@/lib/types";
import { createTeam, addMember, grantProject, revokeGrant } from "./actions";

async function teamDetails(name: string) {
  const [{ members }, { grants }] = await Promise.all([
    coreFetch<{ members: TeamMember[] }>(`/admin/api/teams/${encodeURIComponent(name)}/members`),
    coreFetch<{ grants: string[] }>(`/admin/api/teams/${encodeURIComponent(name)}/grants`),
  ]);
  return { members, grants };
}

export default async function TeamsPage() {
  const { teams } = await coreFetch<{ teams: Team[] }>("/admin/api/teams");
  const details = await Promise.all(teams.map((t) => teamDetails(t.name)));

  return (
    <div>
      <h1>Teams</h1>

      <div className="card">
        <h2>New team</h2>
        <form action={createTeam} className="formrow">
          <input name="name" placeholder="team-name" required />
          <button type="submit">Create</button>
        </form>
      </div>

      {teams.length === 0 && <p className="muted">No teams yet.</p>}

      {teams.map((t, i) => {
        const { members, grants } = details[i];
        return (
          <div className="card" key={t.id}>
            <h2>{t.name}</h2>

            <p className="muted" style={{ marginTop: -6 }}>Members</p>
            <table>
              <thead><tr><th>Email</th><th>Name</th><th>Role</th></tr></thead>
              <tbody>
                {members.length === 0 && <tr><td colSpan={3} className="muted">No members yet.</td></tr>}
                {members.map((m) => (
                  <tr key={m.email}><td>{m.email}</td><td>{m.name}</td><td>{m.role}</td></tr>
                ))}
              </tbody>
            </table>
            <form action={addMember} className="formrow" style={{ marginTop: 10 }}>
              <input type="hidden" name="team" value={t.name} />
              <input name="email" type="email" placeholder="user@company.com" required />
              <select name="role" defaultValue="member">
                <option value="member">member</option>
                <option value="lead">lead</option>
              </select>
              <button type="submit" className="secondary">Add member</button>
            </form>

            <p className="muted" style={{ marginTop: 18 }}>Write-access grants (projects)</p>
            <table>
              <thead><tr><th>Project</th><th></th></tr></thead>
              <tbody>
                {grants.length === 0 && <tr><td colSpan={2} className="muted">No grants — this team's tokens are read-only until granted a project.</td></tr>}
                {grants.map((g) => (
                  <tr key={g}>
                    <td>{g}</td>
                    <td>
                      <form action={revokeGrant}>
                        <input type="hidden" name="team" value={t.name} />
                        <input type="hidden" name="project" value={g} />
                        <button type="submit" className="danger" style={{ padding: "3px 10px" }}>Revoke</button>
                      </form>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            <form action={grantProject} className="formrow" style={{ marginTop: 10 }}>
              <input type="hidden" name="team" value={t.name} />
              <input name="project" placeholder="project-name" required />
              <button type="submit" className="secondary">Grant write access</button>
            </form>
          </div>
        );
      })}
    </div>
  );
}

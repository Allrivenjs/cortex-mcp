import { coreFetch } from "@/lib/api";
import type { ProjectContext } from "@/lib/types";

export default async function ProjectDetailPage({ params }: { params: Promise<{ name: string }> }) {
  const { name } = await params;
  const ctx = await coreFetch<ProjectContext>(`/admin/api/projects/${encodeURIComponent(name)}`);

  if (!ctx.exists) {
    return (
      <div>
        <h1>{name}</h1>
        <p className="muted">No data recorded for this project yet.</p>
      </div>
    );
  }

  return (
    <div>
      <h1>{name}</h1>

      <div className="card">
        <h2>Recent changes</h2>
        {ctx.recent_commits.length === 0 ? (
          <p className="muted">Nothing registered yet.</p>
        ) : (
          <table>
            <thead><tr><th>SHA</th><th>Branch</th><th>What</th><th>Status</th><th>When</th></tr></thead>
            <tbody>
              {ctx.recent_commits.map((c) => (
                <tr key={c.id}>
                  <td className="mono">{c.sha.slice(0, 8)}</td>
                  <td>{c.branch}</td>
                  <td>{c.what}</td>
                  <td><span className="badge">{c.status}</span></td>
                  <td className="muted">{c.committed_at ? new Date(c.committed_at).toLocaleDateString() : "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      <div className="card">
        <h2>Features</h2>
        {ctx.features.length === 0 ? (
          <p className="muted">None recorded.</p>
        ) : (
          <table>
            <thead><tr><th>Name</th><th>Status</th><th>Description</th></tr></thead>
            <tbody>
              {ctx.features.map((f) => (
                <tr key={f.name}>
                  <td>{f.name}</td>
                  <td><span className="badge">{f.status}</span></td>
                  <td className="muted">{f.description}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      <div className="card">
        <h2>Decisions</h2>
        {ctx.decisions.length === 0 ? (
          <p className="muted">None recorded.</p>
        ) : (
          <table>
            <thead><tr><th>Title</th><th>Status</th></tr></thead>
            <tbody>
              {ctx.decisions.map((d, i) => (
                <tr key={i}>
                  <td>{d.title}</td>
                  <td><span className="badge">{d.status}</span></td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      <div className="card">
        <h2>Patterns in use</h2>
        {ctx.patterns.length === 0 ? (
          <p className="muted">None recorded.</p>
        ) : (
          <div>{ctx.patterns.map((p) => <span key={p} className="badge" style={{ marginRight: 6 }}>{p}</span>)}</div>
        )}
      </div>
    </div>
  );
}

import { coreFetch } from "@/lib/api";
import type { StatsOverview, Panel } from "@/lib/types";
import LiveFeed from "./live-feed";
import PanelsForm from "./panels-form";
import { deletePanel } from "./actions";

function pct(n: number, total: number) {
  return total === 0 ? 0 : Math.round((n / total) * 100);
}

export default async function HomePage() {
  const [stats, { panels }] = await Promise.all([
    coreFetch<StatsOverview>("/admin/api/stats?days=7"),
    coreFetch<{ panels: Panel[] }>("/admin/api/panels"),
  ]);

  const today = stats.days.at(-1) ?? {
    day: "", commits: 0, knowledge: 0, decisions: 0, features: 0, breaking: 0,
  };
  const infoPoints = today.commits + today.knowledge + today.decisions + today.features;
  const commitsCoverage = pct(stats.embeddings.commits_embedded, stats.embeddings.commits_total);
  const knowledgeCoverage = pct(stats.embeddings.knowledge_embedded, stats.embeddings.knowledge_total);

  return (
    <div>
      <h1>Stacks</h1>
      <div className="grid">
        <div className="stat"><div className="n">{today.commits}</div><div className="label">Commits today</div></div>
        <div className="stat"><div className="n">{infoPoints}</div><div className="label">Info points today</div></div>
        <div className="stat"><div className="n">{today.breaking}</div><div className="label">Breaking today</div></div>
        <div className="stat"><div className="n">{stats.agents_active_today}</div><div className="label">Agents active today</div></div>
      </div>

      <div className="card">
        <h2>Top projects (7d)</h2>
        {stats.top_projects.length === 0 ? (
          <p className="muted">No activity in the last 7 days.</p>
        ) : (
          <table>
            <thead><tr><th>Project</th><th>Activity</th></tr></thead>
            <tbody>
              {stats.top_projects.map((p) => (
                <tr key={p.project}>
                  <td><a href={`/projects/${encodeURIComponent(p.project)}`}>{p.project}</a></td>
                  <td>{p.total}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      <div className="card">
        <h2>Embedding coverage</h2>
        <p className="muted">
          Commits: {stats.embeddings.commits_embedded}/{stats.embeddings.commits_total} ({commitsCoverage}%)
        </p>
        <p className="muted">
          Knowledge: {stats.embeddings.knowledge_embedded}/{stats.embeddings.knowledge_total} ({knowledgeCoverage}%)
        </p>
      </div>

      <LiveFeed />

      <div className="card">
        <h2>Panels</h2>
        <PanelsForm />
        {panels.length === 0 ? (
          <p className="muted">No custom panels yet.</p>
        ) : (
          <table>
            <thead><tr><th>Title</th><th>Kind</th><th></th></tr></thead>
            <tbody>
              {panels.map((p) => (
                <tr key={p.id}>
                  <td>{p.title}</td>
                  <td><span className="badge">{p.kind}</span></td>
                  <td>
                    <form action={deletePanel}>
                      <input type="hidden" name="id" value={p.id} />
                      <button type="submit" className="danger" style={{ padding: "3px 10px" }}>Remove</button>
                    </form>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}

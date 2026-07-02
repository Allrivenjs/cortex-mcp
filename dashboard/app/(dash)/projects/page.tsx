import { coreFetch } from "@/lib/api";
import type { ProjectSummary } from "@/lib/types";

export default async function ProjectsPage() {
  const { projects } = await coreFetch<{ projects: ProjectSummary[] }>("/admin/api/projects");

  return (
    <div>
      <h1>Projects</h1>
      <div className="card">
        {projects.length === 0 ? (
          <p className="muted">No projects registered in this org yet.</p>
        ) : (
          <table>
            <thead><tr><th>Name</th><th>Commits</th><th>Last activity</th></tr></thead>
            <tbody>
              {projects.map((p) => (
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
    </div>
  );
}

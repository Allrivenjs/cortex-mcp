import { coreFetch } from "@/lib/api";
import type { PlatformOrgSummary } from "@/lib/types";
import CreateOrgForm from "./create-org-form";

export default async function PlatformPage() {
  const { orgs } = await coreFetch<{ orgs: PlatformOrgSummary[] }>("/admin/api/platform/orgs");

  return (
    <div>
      <h1>Platform</h1>
      <p className="muted">Cross-org view — every company running on this instance.</p>

      <div className="card">
        <h2>Onboard a new company</h2>
        <CreateOrgForm />
      </div>

      <div className="card">
        <h2>Orgs ({orgs.length})</h2>
        {orgs.length === 0 ? (
          <p className="muted">No orgs yet.</p>
        ) : (
          <table>
            <thead><tr><th>Org</th><th>Users</th><th>Projects</th><th>Created</th></tr></thead>
            <tbody>
              {orgs.map((o) => (
                <tr key={o.name}>
                  <td>{o.name}</td>
                  <td>{o.users}</td>
                  <td>{o.projects}</td>
                  <td className="muted">{new Date(o.created_at).toLocaleDateString()}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}

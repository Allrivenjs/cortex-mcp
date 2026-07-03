import { coreFetch } from "@/lib/api";
import type { LeakAlert, LeakAlertStatus, LeakRule } from "@/lib/types";
import { setAlertStatus, toggleRule, deleteRule } from "./actions";
import CreateRuleForm from "./create-rule-form";

const TABS: { value: LeakAlertStatus | ""; label: string }[] = [
  { value: "open", label: "Open" },
  { value: "dismissed", label: "Dismissed" },
  { value: "resolved", label: "Resolved" },
  { value: "", label: "All" },
];

export default async function LeaksPage({
  searchParams,
}: {
  searchParams: Promise<{ status?: string }>;
}) {
  const { status: rawStatus } = await searchParams;
  const status = (rawStatus ?? "open") as LeakAlertStatus | "";

  const [{ alerts }, { rules }] = await Promise.all([
    coreFetch<{ alerts: LeakAlert[] }>(`/admin/api/leaks?status=${encodeURIComponent(status)}`),
    coreFetch<{ rules: LeakRule[] }>("/admin/api/leak-rules"),
  ]);

  return (
    <div>
      <h1>Fugas</h1>

      <div className="card">
        <h2>Alerts</h2>
        <div className="formrow" style={{ marginBottom: 12 }}>
          {TABS.map((t) => (
            <a
              key={t.value}
              href={`/leaks?status=${t.value}`}
              className={`badge ${status === t.value ? "ok" : ""}`}
            >
              {t.label}
            </a>
          ))}
        </div>
        {alerts.length === 0 ? (
          <p className="muted">No alerts for this filter.</p>
        ) : (
          <table>
            <thead><tr><th>Project</th><th>Rule</th><th>Severity</th><th>Source</th><th>Excerpt</th><th>When</th><th></th></tr></thead>
            <tbody>
              {alerts.map((a) => (
                <tr key={a.id}>
                  <td><a href={`/projects/${encodeURIComponent(a.project)}`}>{a.project}</a></td>
                  <td>{a.rule_name}</td>
                  <td><span className={`badge ${a.severity === "high" ? "danger" : ""}`}>{a.severity}</span></td>
                  <td className="muted">{a.source}</td>
                  <td className="mono">{a.excerpt}</td>
                  <td className="muted">{new Date(a.created_at).toLocaleString()}</td>
                  <td>
                    {a.status === "open" && (
                      <div className="formrow">
                        <form action={setAlertStatus}>
                          <input type="hidden" name="id" value={a.id} />
                          <input type="hidden" name="status" value="dismissed" />
                          <button type="submit" className="secondary" style={{ padding: "3px 10px" }}>Dismiss</button>
                        </form>
                        <form action={setAlertStatus}>
                          <input type="hidden" name="id" value={a.id} />
                          <input type="hidden" name="status" value="resolved" />
                          <button type="submit" style={{ padding: "3px 10px" }}>Resolve</button>
                        </form>
                      </div>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      <div className="card">
        <h2>Rules</h2>
        <CreateRuleForm />
        <table>
          <thead><tr><th>Name</th><th>Pattern</th><th>Severity</th><th>Type</th><th></th></tr></thead>
          <tbody>
            {rules.map((r) => (
              <tr key={r.id}>
                <td>{r.name}</td>
                <td className="mono muted">{r.pattern}</td>
                <td><span className="badge">{r.severity}</span></td>
                <td className="muted">{r.builtin ? "builtin" : "custom"}</td>
                <td>
                  <div className="formrow">
                    <form action={toggleRule}>
                      <input type="hidden" name="id" value={r.id} />
                      <input type="hidden" name="enabled" value={(!r.enabled).toString()} />
                      <button type="submit" className="secondary" style={{ padding: "3px 10px" }}>
                        {r.enabled ? "Disable" : "Enable"}
                      </button>
                    </form>
                    {!r.builtin && (
                      <form action={deleteRule}>
                        <input type="hidden" name="id" value={r.id} />
                        <button type="submit" className="danger" style={{ padding: "3px 10px" }}>Remove</button>
                      </form>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

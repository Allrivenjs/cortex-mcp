import type { LicenseState } from "@/lib/types";

// Shown to regular tenant users when the instance is locked. Superadmins
// never see this — DashLayout redirects them straight to /license (Vendor
// Console) instead, since they're the ones who can actually fix it.
export default function LicenseLock({ state }: { state: LicenseState }) {
  return (
    <div className="shell" style={{ gridTemplateColumns: "1fr" }}>
      <main className="main">
        <div className="card" style={{ maxWidth: 520, margin: "10vh auto" }}>
          <h1>Instance locked</h1>
          <p className="muted">
            {state.reason ?? "This Cortex instance is locked."} All API and dashboard functionality is
            disabled until a valid license is applied.
          </p>
          {state.org && <p className="muted">Org: {state.org} · Plan: {state.plan}</p>}
          <p className="muted">Contact your platform administrator to apply a new license.</p>
        </div>
      </main>
    </div>
  );
}

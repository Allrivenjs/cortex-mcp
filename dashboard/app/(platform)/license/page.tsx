import { coreFetch } from "@/lib/api";
import type { LicenseState } from "@/lib/types";
import ApplyLicenseForm from "./apply-license-form";

export default async function LicensePage() {
  const state = await coreFetch<LicenseState>("/admin/api/license");

  return (
    <div>
      <h1>License</h1>

      <div className="card">
        <h2>Current state</h2>
        {!state.enabled ? (
          <p className="muted">Free self-host mode — no CORTEX_LICENSE configured, nothing is gated.</p>
        ) : (
          <>
            <p>
              Status: <span className={`badge ${state.status === "locked" ? "danger" : "ok"}`}>{state.status}</span>
              {state.reason && <span className="muted"> — {state.reason}</span>}
            </p>
            <p className="muted">
              Instance: {state.instance_id} · Org: {state.org} · Plan: {state.plan}
              {state.expires_at && <> · Expires: {new Date(state.expires_at).toLocaleString()}</>}
            </p>
          </>
        )}
      </div>

      <div className="card">
        <h2>Apply a license</h2>
        <p className="muted">
          Paste a signed license file (from `cortex license sign`). Applying takes effect immediately,
          no restart needed — including clearing a locked state.
        </p>
        <ApplyLicenseForm />
      </div>
    </div>
  );
}

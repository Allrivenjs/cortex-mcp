"use client";

import { useActionState } from "react";
import { applyLicense } from "@/app/license-actions";

export default function ApplyLicenseForm() {
  const [state, formAction, pending] = useActionState(applyLicense, {});

  return (
    <form action={formAction}>
      <textarea
        name="license"
        placeholder="Paste the signed license JSON here"
        rows={8}
        className="mono"
        style={{ width: "100%", marginTop: 12 }}
        required
      />
      <button type="submit" disabled={pending} style={{ marginTop: 8 }}>
        {pending ? "Applying…" : "Apply license"}
      </button>
      {state.error && <p className="error">{state.error}</p>}
    </form>
  );
}

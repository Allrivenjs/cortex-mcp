"use client";

import { useActionState } from "react";
import { createOrg } from "./actions";

export default function CreateOrgForm() {
  const [state, formAction, pending] = useActionState(createOrg, {});

  return (
    <form action={formAction} className="formrow">
      <input name="org" placeholder="Org / company name" required />
      <input name="owner_email" type="email" placeholder="Owner email" required />
      <input name="owner_password" type="password" placeholder="Owner password" required />
      <input name="owner_name" placeholder="Owner name (optional)" />
      <button type="submit" disabled={pending}>{pending ? "Creating…" : "Create company"}</button>
      {state.error && <p className="error">{state.error}</p>}
      {state.created && <p className="muted">{state.created}</p>}
    </form>
  );
}

"use client";

import { useActionState } from "react";
import { createRule } from "./actions";

export default function CreateRuleForm() {
  const [state, formAction, pending] = useActionState(createRule, {});

  return (
    <form action={formAction} className="formrow">
      <input name="name" placeholder="Rule name" required />
      <input name="pattern" placeholder="regex pattern" className="mono" required />
      <select name="severity" defaultValue="medium">
        <option value="low">low</option>
        <option value="medium">medium</option>
        <option value="high">high</option>
      </select>
      <button type="submit" disabled={pending}>{pending ? "Adding…" : "Add rule"}</button>
      {state.error && <p className="error">{state.error}</p>}
    </form>
  );
}

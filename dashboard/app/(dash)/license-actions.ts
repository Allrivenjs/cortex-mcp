"use server";

import { revalidatePath } from "next/cache";
import { coreFetch } from "@/lib/api";
import type { LicenseState } from "@/lib/types";

export async function applyLicense(
  _prev: { error?: string },
  formData: FormData,
): Promise<{ error?: string }> {
  const raw = String(formData.get("license") ?? "").trim();
  if (!raw) return { error: "Paste the license JSON." };
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return { error: "Not valid JSON." };
  }
  try {
    const state = await coreFetch<LicenseState>("/admin/api/license", {
      method: "POST",
      body: JSON.stringify({ license: parsed }),
    });
    if (state.status === "locked") {
      return { error: `License applied but instance is still locked: ${state.reason ?? "unknown reason"}` };
    }
    revalidatePath("/", "layout");
    return {};
  } catch (e) {
    return { error: e instanceof Error ? e.message : "Failed to apply license." };
  }
}

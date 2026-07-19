"use server";

import { revalidatePath } from "next/cache";
import { coreFetch } from "@/lib/api";
import type { User } from "@/lib/types";

export async function createOrg(
  _prev: { error?: string; created?: string },
  formData: FormData,
): Promise<{ error?: string; created?: string }> {
  const org = String(formData.get("org") ?? "").trim();
  const ownerEmail = String(formData.get("owner_email") ?? "").trim();
  const ownerPassword = String(formData.get("owner_password") ?? "");
  const ownerName = String(formData.get("owner_name") ?? "").trim();
  if (!org || !ownerEmail || !ownerPassword) {
    return { error: "Org name, owner email and owner password are required." };
  }
  try {
    const owner = await coreFetch<User>("/admin/api/platform/orgs", {
      method: "POST",
      body: JSON.stringify({ org, owner_email: ownerEmail, owner_password: ownerPassword, owner_name: ownerName }),
    });
    revalidatePath("/companies");
    return { created: `Org "${org}" created — owner login: ${owner.email}` };
  } catch (e) {
    return { error: e instanceof Error ? e.message : "Failed to create org." };
  }
}

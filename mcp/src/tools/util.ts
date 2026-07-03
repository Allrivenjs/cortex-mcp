import type { Config } from "../config.js";
import { readHead } from "../git.js";

// resolveProject picks the project name: explicit arg > configured default >
// the current repo's name (from git). Returns "" if none can be determined.
export function resolveProject(arg: string | undefined, cfg: Config): string {
  if (arg) return arg;
  if (cfg.project) return cfg.project;
  try {
    return readHead().repo;
  } catch {
    return "";
  }
}

// capField truncates a free-text field to at most `max` characters (default:
// cfg.fieldCap), so one verbose why/risks/content field can't blow out an
// otherwise-reasonable tool response. Applied to normal (non-brief) output;
// brief mode drops these fields entirely instead.
export function capField(s: string, max: number): string {
  if (s.length <= max) return s;
  return s.slice(0, max - 1) + "…";
}

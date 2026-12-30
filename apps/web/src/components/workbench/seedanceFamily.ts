export type SeedanceIdentity = {
  code: string;
  display_name?: string | null;
  sort_order?: number;
};

export type VideoFamilyId = "seedance" | "s2";

export type SidebarEntry<T> =
  | { kind: "model"; model: T }
  | { kind: "seedance"; family: VideoFamilyId; models: T[] };

const S2_FAMILY_PATTERN = /^s2(?:\.\d+)(?:$|[-_\s].*)/i;

export function videoFamilyId(model: SeedanceIdentity): VideoFamilyId | null {
  const code = model.code.trim();
  const name = (model.display_name || "").trim();
  if (/seedance/i.test(`${code} ${name}`)) return "seedance";
  if (S2_FAMILY_PATTERN.test(code) || S2_FAMILY_PATTERN.test(name)) return "s2";
  return null;
}

export function isSeedanceFamilyModel(model: SeedanceIdentity) {
  return videoFamilyId(model) !== null;
}

function seedanceVariantRank(model: SeedanceIdentity) {
  const text = `${model.code} ${model.display_name || ""}`.toLowerCase();
  let band = 50;
  if (/2\.5|2-5|2_5/.test(text)) band = 10;
  else if (/mini/.test(text)) band = 40;
  else if (/fast/.test(text)) band = 30;
  else if (/2\.0|2-0|2_0/.test(text)) band = 20;
  return band * 1000 + (model.sort_order ?? 0);
}

export function compareSeedanceVariants(left: SeedanceIdentity, right: SeedanceIdentity) {
  return seedanceVariantRank(left) - seedanceVariantRank(right) || left.code.localeCompare(right.code);
}

/** Collapse two or more variants of the same video family into one sidebar entry. */
export function groupSeedanceModels<T extends SeedanceIdentity>(models: T[]): SidebarEntry<T>[] {
  const families = new Map<VideoFamilyId, T[]>();
  for (const model of models) {
    const family = videoFamilyId(model);
    if (!family) continue;
    const list = families.get(family) ?? [];
    list.push(model);
    families.set(family, list);
  }

  const collapsible = new Map<VideoFamilyId, T[]>();
  for (const [family, list] of families) {
    if (list.length >= 2) collapsible.set(family, [...list].sort(compareSeedanceVariants));
  }
  if (collapsible.size === 0) return models.map((model) => ({ kind: "model", model }));

  const inserted = new Set<VideoFamilyId>();
  const entries: SidebarEntry<T>[] = [];
  for (const model of models) {
    const family = videoFamilyId(model);
    const grouped = family ? collapsible.get(family) : undefined;
    if (!family || !grouped) {
      entries.push({ kind: "model", model });
      continue;
    }
    if (!inserted.has(family)) {
      entries.push({ kind: "seedance", family, models: grouped });
      inserted.add(family);
    }
  }
  return entries;
}

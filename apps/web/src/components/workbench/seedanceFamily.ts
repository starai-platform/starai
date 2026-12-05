export type SeedanceIdentity = {
  code: string;
  display_name?: string | null;
  sort_order?: number;
};

export type SidebarEntry<T> =
  | { kind: "model"; model: T }
  | { kind: "seedance"; models: T[] };

export function isSeedanceFamilyModel(model: SeedanceIdentity) {
  return /seedance/i.test(`${model.code} ${model.display_name || ""}`);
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

/** Collapse two or more Seedance variants into one sidebar entry, keeping every other model in place. */
export function groupSeedanceModels<T extends SeedanceIdentity>(models: T[]): SidebarEntry<T>[] {
  const family = models.filter(isSeedanceFamilyModel);
  if (family.length < 2) return models.map((model) => ({ kind: "model", model }));
  const sorted = [...family].sort(compareSeedanceVariants);
  const entries: SidebarEntry<T>[] = [];
  let inserted = false;
  for (const model of models) {
    if (!isSeedanceFamilyModel(model)) {
      entries.push({ kind: "model", model });
      continue;
    }
    if (!inserted) {
      entries.push({ kind: "seedance", models: sorted });
      inserted = true;
    }
  }
  return entries;
}

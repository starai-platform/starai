export function seedanceBillingLabel(input: {
  modelName?: string;
  templateKey?: string;
  templateLabel?: string;
  variantLabel?: string;
}) {
  const templateKey = input.templateKey ?? "";
  const modelName = input.modelName ?? "";
  const fromTemplate = String(input.templateLabel ?? "")
    .replace(/^[^·]*·\s*/, "")
    .replace(/^Doubao\s+/i, "")
    .trim();
  if (/^Seedance\b/i.test(fromTemplate)) return fromTemplate;
  if (/(?:seedance[_-]2[_-]5|seedance-2\.5|seedance_2_5)/i.test(`${templateKey} ${modelName}`)) {
    return "Seedance 2.5";
  }
  const variantLabel = String(input.variantLabel || "Standard").trim();
  return `Seedance 2.0 ${variantLabel}`.trim();
}

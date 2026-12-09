import type { ModelUsageGroup, ModelUsageModelTotals } from './api';

/** Provider keys whose raw name does not say which product serves them. */
const PROVIDER_LABELS: Record<string, string> = {
  claude: 'claude (Claude Code)',
};

export const formatModelUsageProvider = (provider: string): string =>
  PROVIDER_LABELS[provider.toLowerCase()] ?? provider;

const lastUsedFormat = new Intl.DateTimeFormat('en-US', {
  month: 'short',
  day: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
});

/** "Dec 9, 08:00 PM", or "—" when the model was never used. */
export const formatLastUsed = (value: string | null): string => {
  const ms = value ? Date.parse(value) : NaN;
  return Number.isFinite(ms) ? lastUsedFormat.format(ms) : '—';
};

/** Splits the "patterns" field on commas and newlines, trimming and de-duplicating. */
export const parseModelPatterns = (text: string): string[] => {
  const seen = new Set<string>();
  const patterns: string[] = [];
  for (const part of text.split(/[,\n]/)) {
    const pattern = part.trim();
    if (!pattern || seen.has(pattern)) continue;
    seen.add(pattern);
    patterns.push(pattern);
  }
  return patterns;
};

/**
 * Mirrors the backend's modelusage.NormalizeModel: lowercase, provider prefix ("devin/") and
 * thinking suffixes ("(high)", "-thinking") removed, and ".", "_", spaces turned into "-".
 */
export const normalizeModelId = (model: string): string => {
  let value = model.trim().toLowerCase();
  const slash = value.lastIndexOf('/');
  if (slash >= 0) value = value.slice(slash + 1);
  const paren = value.indexOf('(');
  if (paren >= 0) value = value.slice(0, paren);
  const dashed = value.replace(/[._ -]+/g, '-').replace(/^-+|-+$/g, '');
  return dashed.endsWith('-thinking') ? dashed.slice(0, -'-thinking'.length) : dashed;
};

const matchesPattern = (pattern: string, normalized: string): boolean =>
  pattern.endsWith('*') ? normalized.startsWith(pattern.slice(0, -1)) : normalized === pattern;

export interface ModelUsageSuggestion {
  /** Normalized model id; adding it as a group name with no patterns matches it by name. */
  name: string;
  providers: string[];
  totalTokens: number;
  requests: number;
}

/**
 * Builds quick-add suggestions from the seen model ids: one per normalized id that no existing
 * group covers, most-used first.
 */
export const buildModelUsageSuggestions = (
  models: readonly ModelUsageModelTotals[],
  groups: readonly ModelUsageGroup[],
  limit = 12
): ModelUsageSuggestion[] => {
  const patterns = groups.flatMap((group) => group.patterns);
  // Adding a group replaces one with the same name, so never suggest an existing name.
  const names = new Set(groups.map((group) => group.name.trim().toLowerCase()));
  const byName = new Map<string, ModelUsageSuggestion>();
  for (const model of models) {
    const name = normalizeModelId(model.model);
    if (!name || names.has(name) || patterns.some((pattern) => matchesPattern(pattern, name))) continue;
    const entry = byName.get(name) ?? { name, providers: [], totalTokens: 0, requests: 0 };
    if (!entry.providers.includes(model.provider)) entry.providers.push(model.provider);
    entry.totalTokens += model.totalTokens;
    entry.requests += model.requests;
    byName.set(name, entry);
  }
  return [...byName.values()]
    .sort((a, b) => b.totalTokens - a.totalTokens || b.requests - a.requests || a.name.localeCompare(b.name))
    .slice(0, limit);
};

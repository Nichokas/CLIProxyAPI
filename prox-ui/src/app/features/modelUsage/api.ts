import { apiClient } from '@/services/api';
import { isRecord } from '@/utils/helpers';

const MODEL_USAGE_PATH = '/observability/usage/models';
const MODEL_USAGE_GROUPS_PATH = `${MODEL_USAGE_PATH}/groups`;

export interface ModelUsageTotals {
  requests: number;
  failed: number;
  inputTokens: number;
  outputTokens: number;
  reasoningTokens: number;
  cachedTokens: number;
  totalTokens: number;
  /** ISO timestamp, or null when the backend reports Go's zero time. */
  lastUsed: string | null;
}

export interface ModelUsageProviderTotals extends ModelUsageTotals {
  provider: string;
  models: string[];
}

export interface ModelUsageGroup {
  name: string;
  patterns: string[];
  total: ModelUsageTotals;
  providers: ModelUsageProviderTotals[];
}

export interface ModelUsageModelTotals extends ModelUsageTotals {
  provider: string;
  model: string;
}

export interface ModelUsageSnapshot {
  groups: ModelUsageGroup[];
  models: ModelUsageModelTotals[];
}

const readNumber = (value: unknown): number =>
  typeof value === 'number' && Number.isFinite(value) ? value : 0;

const readString = (value: unknown): string => (typeof value === 'string' ? value : '');

const readStrings = (value: unknown): string[] =>
  Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : [];

const readArray = (value: unknown): unknown[] => (Array.isArray(value) ? value : []);

/** Go serializes an unset time.Time as year 1; treat that and unparsable values as "never". */
const readLastUsed = (value: unknown): string | null => {
  if (typeof value !== 'string' || !value) return null;
  const ms = Date.parse(value);
  if (!Number.isFinite(ms) || new Date(ms).getUTCFullYear() <= 1) return null;
  return value;
};

const normalizeTotals = (raw: unknown): ModelUsageTotals => {
  const record = isRecord(raw) ? raw : {};
  return {
    requests: readNumber(record.requests),
    failed: readNumber(record.failed),
    inputTokens: readNumber(record.input_tokens),
    outputTokens: readNumber(record.output_tokens),
    reasoningTokens: readNumber(record.reasoning_tokens),
    cachedTokens: readNumber(record.cached_tokens),
    totalTokens: readNumber(record.total_tokens),
    lastUsed: readLastUsed(record.last_used),
  };
};

export const normalizeModelUsageSnapshot = (raw: unknown): ModelUsageSnapshot => {
  const record = isRecord(raw) ? raw : {};
  const groups = readArray(record.groups)
    .filter(isRecord)
    .map((group) => ({
      name: readString(group.name),
      patterns: readStrings(group.patterns),
      total: normalizeTotals(group.total),
      providers: readArray(group.providers)
        .filter(isRecord)
        .map((provider) => ({
          ...normalizeTotals(provider),
          provider: readString(provider.provider),
          models: readStrings(provider.models),
        })),
    }))
    .filter((group) => group.name !== '');
  const models = readArray(record.models)
    .filter(isRecord)
    .map((model) => ({
      ...normalizeTotals(model),
      provider: readString(model.provider),
      model: readString(model.model),
    }))
    .filter((model) => model.model !== '');
  return { groups, models };
};

export const modelUsageApi = {
  getSnapshot: async (): Promise<ModelUsageSnapshot> => {
    try {
      return normalizeModelUsageSnapshot(await apiClient.get<unknown>(MODEL_USAGE_PATH));
    } catch (error) {
      if (isRecord(error) && error.status === 404) {
        throw new Error('This server has no model usage endpoint. Update CLIProxyAPI to a version with model usage.');
      }
      throw error;
    }
  },

  resetCounters: () => apiClient.delete(MODEL_USAGE_PATH),

  /** Adds a group, or replaces the one with the same name (case-insensitive). Empty models match by name. */
  saveGroup: (name: string, models: string[]) =>
    apiClient.post(MODEL_USAGE_GROUPS_PATH, { name, ...(models.length > 0 ? { models } : {}) }),

  deleteGroup: (name: string) => apiClient.delete(MODEL_USAGE_GROUPS_PATH, { params: { name } }),
};

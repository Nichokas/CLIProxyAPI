import { describe, expect, test } from 'bun:test';
import { normalizeModelUsageSnapshot } from '../src/app/features/modelUsage/api';
import {
  buildModelUsageSuggestions,
  formatLastUsed,
  formatModelUsageProvider,
  normalizeModelId,
  parseModelPatterns,
} from '../src/app/features/modelUsage/logic';

const totals = (overrides: Record<string, unknown> = {}) => ({
  requests: 1,
  failed: 0,
  input_tokens: 10,
  output_tokens: 5,
  reasoning_tokens: 0,
  cached_tokens: 2,
  total_tokens: 15,
  last_used: '2026-05-01T10:00:00Z',
  ...overrides,
});

describe('model usage snapshot normalization', () => {
  test('maps backend fields and treats Go zero time as never used', () => {
    const snapshot = normalizeModelUsageSnapshot({
      groups: [
        {
          name: 'Claude Opus 5.5',
          patterns: ['claude-opus-5-5'],
          total: totals({ requests: 3, last_used: '0001-01-01T00:00:00Z' }),
          providers: [{ provider: 'kiro', models: ['claude-opus-5.5'], ...totals() }],
        },
        { patterns: [] },
      ],
      models: [{ provider: 'kiro', model: 'claude-opus-5.5', ...totals() }, { provider: 'x' }],
    });
    expect(snapshot.groups).toHaveLength(1);
    expect(snapshot.groups[0].total).toEqual({
      requests: 3,
      failed: 0,
      inputTokens: 10,
      outputTokens: 5,
      reasoningTokens: 0,
      cachedTokens: 2,
      totalTokens: 15,
      lastUsed: null,
    });
    expect(snapshot.groups[0].providers[0]).toMatchObject({
      provider: 'kiro',
      models: ['claude-opus-5.5'],
      lastUsed: '2026-05-01T10:00:00Z',
    });
    expect(snapshot.models).toHaveLength(1);
  });

  test('tolerates a missing or malformed body', () => {
    expect(normalizeModelUsageSnapshot(null)).toEqual({ groups: [], models: [] });
    expect(normalizeModelUsageSnapshot({ groups: 'x', models: [1] })).toEqual({ groups: [], models: [] });
  });
});

describe('model usage helpers', () => {
  test('labels the claude provider as Claude Code and leaves others alone', () => {
    expect(formatModelUsageProvider('claude')).toBe('claude (Claude Code)');
    expect(formatModelUsageProvider('kiro')).toBe('kiro');
  });

  test('formats last used as a short month, day and time', () => {
    const local = new Date(2026, 11, 9, 20, 0).toISOString();
    expect(formatLastUsed(local)).toBe('Dec 9, 08:00 PM');
    expect(formatLastUsed(null)).toBe('—');
  });

  test('parses comma or newline separated patterns', () => {
    expect(parseModelPatterns(' claude-opus-5-5, claude-opus-5*\n,claude-opus-5-5 ')).toEqual([
      'claude-opus-5-5',
      'claude-opus-5*',
    ]);
    expect(parseModelPatterns('  ')).toEqual([]);
  });

  test('normalizes model ids like the backend', () => {
    expect(normalizeModelId('Claude Opus 5.5')).toBe('claude-opus-5-5');
    expect(normalizeModelId('devin/claude-opus-5-5')).toBe('claude-opus-5-5');
    expect(normalizeModelId('claude-opus-5-5-thinking')).toBe('claude-opus-5-5');
    expect(normalizeModelId('claude_opus_5.5(high)')).toBe('claude-opus-5-5');
    expect(normalizeModelId('--gpt..5--')).toBe('gpt-5');
  });

  test('suggests uncovered models merged by normalized id, most used first', () => {
    const model = (provider: string, id: string, totalTokens: number) => ({
      ...normalizeModelUsageSnapshot({ models: [{ provider, model: id, ...totals() }] }).models[0],
      totalTokens,
    });
    const models = [
      model('kiro', 'claude-opus-5.5', 100),
      model('devin', 'devin/claude-opus-5-5', 50),
      model('codex', 'gpt-5.5', 500),
      model('claude', 'claude-sonnet-5', 10),
    ];
    const groups = normalizeModelUsageSnapshot({ groups: [{ name: 'Sonnet', patterns: ['claude-sonnet*'] }] }).groups;
    expect(buildModelUsageSuggestions(models, groups)).toEqual([
      { name: 'gpt-5-5', providers: ['codex'], totalTokens: 500, requests: 1 },
      { name: 'claude-opus-5-5', providers: ['kiro', 'devin'], totalTokens: 150, requests: 2 },
    ]);
  });

  test('never suggests an existing group name, so quick add cannot overwrite its patterns', () => {
    const models = normalizeModelUsageSnapshot({ models: [{ provider: 'codex', model: 'gpt-5', ...totals() }] }).models;
    const groups = normalizeModelUsageSnapshot({ groups: [{ name: 'gpt-5', patterns: ['azure-gpt-5'] }] }).groups;
    expect(buildModelUsageSuggestions(models, groups)).toEqual([]);
  });
});

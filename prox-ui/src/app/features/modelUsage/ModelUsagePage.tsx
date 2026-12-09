import { useMemo, useState, type FormEvent, type ReactNode } from 'react';
import { useNotificationStore } from '@/stores';
import { formatCompactNumber } from '@/utils/format';
import { Icon } from '~/components/Icon';
import { Button, Empty, IconButton, Input, PageHeader, Spinner, cx } from '~/components/ui';
import { createResource, errorMessage } from '~/lib/resource';
import { modelUsageApi, type ModelUsageTotals } from './api';
import { buildModelUsageSuggestions, formatLastUsed, formatModelUsageProvider, parseModelPatterns } from './logic';
import s from './ModelUsagePage.module.css';

const useModelUsage = createResource(modelUsageApi.getSnapshot);

function TotalsCells({ totals }: { totals: ModelUsageTotals }) {
  const tokens = (value: number) => (
    <td className={s.num} title={value.toLocaleString()}>
      {formatCompactNumber(value)}
    </td>
  );
  return (
    <>
      <td className={s.num}>{totals.requests.toLocaleString()}</td>
      <td className={cx(s.num, totals.failed > 0 && s.failed)}>{totals.failed.toLocaleString()}</td>
      {tokens(totals.inputTokens)}
      {tokens(totals.outputTokens)}
      {tokens(totals.cachedTokens)}
      {tokens(totals.totalTokens)}
      <td className={s.num}>{formatLastUsed(totals.lastUsed)}</td>
    </>
  );
}

function UsageTable({ idHeader, children }: { idHeader: string; children: ReactNode }) {
  return (
    <table className={s.table}>
      <colgroup>
        <col className={s.colProvider} />
        <col />
        <col className={s.colCount} />
        <col className={s.colCount} />
        <col className={s.colTokens} />
        <col className={s.colTokens} />
        <col className={s.colTokens} />
        <col className={s.colTokens} />
        <col className={s.colLast} />
      </colgroup>
      <thead>
        <tr>
          <th>Provider</th>
          <th>{idHeader}</th>
          <th className={s.num}>Requests</th>
          <th className={s.num}>Failed</th>
          <th className={s.num}>Input</th>
          <th className={s.num}>Output</th>
          <th className={s.num}>Cached</th>
          <th className={s.num}>Total</th>
          <th className={s.num}>Last used</th>
        </tr>
      </thead>
      {children}
    </table>
  );
}

export function ModelUsagePage() {
  const usage = useModelUsage();
  const notify = useNotificationStore((st) => st.showNotification);
  const confirm = useNotificationStore((st) => st.showConfirmation);
  const [name, setName] = useState('');
  const [patterns, setPatterns] = useState('');
  const [saving, setSaving] = useState(false);

  const snapshot = usage.data;
  const suggestions = useMemo(
    () => (snapshot ? buildModelUsageSuggestions(snapshot.models, snapshot.groups) : []),
    [snapshot]
  );

  const saveGroup = async (groupName: string, models: string[]) => {
    setSaving(true);
    try {
      await modelUsageApi.saveGroup(groupName, models);
      notify(`Saved ${groupName}`, 'success');
      await usage.refresh();
      return true;
    } catch (error) {
      notify(`Could not save ${groupName}: ${errorMessage(error)}`, 'error');
      return false;
    } finally {
      setSaving(false);
    }
  };

  const onSubmit = async (event: FormEvent) => {
    event.preventDefault();
    const groupName = name.trim();
    if (groupName && (await saveGroup(groupName, parseModelPatterns(patterns)))) {
      setName('');
      setPatterns('');
    }
  };

  const onDelete = (groupName: string) =>
    confirm({
      title: 'Delete model',
      message: `Stop tracking ${groupName}? Usage counters are kept.`,
      confirmText: 'Delete',
      variant: 'danger',
      onConfirm: async () => {
        try {
          await modelUsageApi.deleteGroup(groupName);
          await usage.refresh();
        } catch (error) {
          notify(`Could not delete ${groupName}: ${errorMessage(error)}`, 'error');
        }
      },
    });

  const onReset = () =>
    confirm({
      title: 'Reset model usage',
      message: 'Clear all per-model usage counters? Your model list is kept.',
      confirmText: 'Reset counters',
      variant: 'danger',
      onConfirm: async () => {
        try {
          await modelUsageApi.resetCounters();
          notify('Model usage counters reset', 'success');
          await usage.refresh();
        } catch (error) {
          notify(`Could not reset model usage: ${errorMessage(error)}`, 'error');
        }
      },
    });

  return (
    <div>
      <PageHeader
        title="Model Usage"
        meta={snapshot && `${snapshot.groups.length} tracked · ${snapshot.models.length} seen`}
        actions={
          <Button variant="danger" disabled={!snapshot} onClick={onReset}>
            Reset counters
          </Button>
        }
      />
      <p className={s.subtitle}>
        Usage for one model merged across every provider that serves it, for example Claude Opus 5.5 through Kiro,
        Claude Code, and Devin.
      </p>

      {usage.error && (
        <div className={s.error}>
          {snapshot ? 'Could not refresh model usage; showing the last loaded numbers' : 'Could not load model usage'}:{' '}
          {usage.error}
        </div>
      )}
      {!snapshot ? (
        !usage.error && (
          <div className={s.card}>
            <Spinner />
          </div>
        )
      ) : (
        <div className={s.cards}>
          <section className={s.card}>
            <form className={s.addForm} onSubmit={(event) => void onSubmit(event)}>
              <label className={s.field}>
                <span>Model name</span>
                <Input
                  value={name}
                  placeholder="e.g. Claude Opus 5.5"
                  disabled={saving}
                  onChange={(event) => setName(event.target.value)}
                />
              </label>
              <label className={cx(s.field, s.fieldWide)}>
                <span>Model ids (optional)</span>
                <Input
                  value={patterns}
                  placeholder="e.g. claude-opus-5-5, claude-opus-5*"
                  disabled={saving}
                  onChange={(event) => setPatterns(event.target.value)}
                />
              </label>
              <Button type="submit" variant="primary" icon="plus" disabled={saving || !name.trim()}>
                Add model
              </Button>
            </form>
            <p className={s.hint}>
              Comma-separated ids; a trailing * matches a prefix. Leave empty to match by name: Claude Opus 5.5 matches
              claude-opus-5-5.
            </p>
            {suggestions.length > 0 && (
              <div className={s.chips}>
                <span className={s.chipsLabel}>Quick add</span>
                {suggestions.map((suggestion) => (
                  <button
                    key={suggestion.name}
                    type="button"
                    className={s.chip}
                    disabled={saving}
                    title={suggestion.providers.map(formatModelUsageProvider).join(', ')}
                    onClick={() => void saveGroup(suggestion.name, [])}
                  >
                    <Icon name="plus" size={12} />
                    {suggestion.name}
                  </button>
                ))}
              </div>
            )}
          </section>

          {snapshot.groups.length === 0 ? (
            <div className={s.card}>
              <Empty title="No models added">Add a model to see its usage merged across providers.</Empty>
            </div>
          ) : (
            snapshot.groups.map((group) => (
              <section key={group.name} className={s.card}>
                <div className={s.cardTop}>
                  <span className={s.cardName}>{group.name}</span>
                  <span className={s.patterns}>
                    {group.patterns.map((pattern) => (
                      <code key={pattern}>{pattern}</code>
                    ))}
                  </span>
                  <IconButton
                    icon="trash"
                    label={`Delete ${group.name}`}
                    className={s.delete}
                    onClick={() => onDelete(group.name)}
                  />
                </div>
                {group.providers.length === 0 ? (
                  <p className={s.muted}>No usage recorded for this model yet.</p>
                ) : (
                  <UsageTable idHeader="Model ids">
                    <tbody>
                      {group.providers.map((provider) => (
                        <tr key={provider.provider}>
                          <td className={s.provider}>{formatModelUsageProvider(provider.provider)}</td>
                          <td className={s.ids} title={provider.models.join(', ')}>
                            {provider.models.join(', ')}
                          </td>
                          <TotalsCells totals={provider} />
                        </tr>
                      ))}
                    </tbody>
                    <tfoot>
                      <tr>
                        <th scope="row" colSpan={2}>
                          Total
                        </th>
                        <TotalsCells totals={group.total} />
                      </tr>
                    </tfoot>
                  </UsageTable>
                )}
              </section>
            ))
          )}

          <section className={s.card}>
            <div className={s.cardTop}>
              <span className={s.cardName}>Models seen</span>
            </div>
            {snapshot.models.length === 0 ? (
              <p className={s.muted}>No requests recorded yet.</p>
            ) : (
              <UsageTable idHeader="Model id">
                <tbody>
                  {snapshot.models.map((model) => (
                    <tr key={`${model.provider}\u0000${model.model}`}>
                      <td className={s.provider}>{formatModelUsageProvider(model.provider)}</td>
                      <td className={s.ids} title={model.model}>
                        {model.model}
                      </td>
                      <TotalsCells totals={model} />
                    </tr>
                  ))}
                </tbody>
              </UsageTable>
            )}
          </section>
        </div>
      )}
    </div>
  );
}

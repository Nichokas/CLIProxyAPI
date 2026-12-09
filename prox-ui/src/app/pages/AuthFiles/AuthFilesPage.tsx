import { useState } from 'react';
import { authFilesApi } from '@/services/api';
import { useNotificationStore } from '@/stores';
import { ProviderIcon, providerMeta } from '~/components/providers';
import { Badge, Button, Empty, PageHeader, Segmented, Spinner } from '~/components/ui';
import { PRIORITY_TIERS, PRIORITY_TIER_HELP, priorityTierLabel, priorityTierValue, resolvePriorityTier, type PriorityTierId } from '~/features/authFiles/priorityTier';
import { useCredentials } from '~/lib/credentials';
import { maskEmail } from '~/lib/format';
import { errorMessage } from '~/lib/resource';
import s from './AuthFilesPage.module.css';

const TIER_OPTIONS = PRIORITY_TIERS.map((tier) => ({ value: tier.id, label: tier.label }));

export function AuthFilesPage() {
  const credentials = useCredentials();
  const notify = useNotificationStore((st) => st.showNotification);
  const [showEmails, setShowEmails] = useState(false);
  const [saving, setSaving] = useState<string | null>(null);
  const files = [...(credentials.data ?? [])].sort((a, b) => a.name.localeCompare(b.name));

  const setTier = async (name: string, id: PriorityTierId) => {
    setSaving(name);
    try {
      await authFilesApi.patchFields(name, { priority: priorityTierValue(id) });
      await credentials.refresh();
    } catch (error) {
      notify(`Could not set the tier for ${name}: ${errorMessage(error)}`, 'error');
    } finally {
      setSaving(null);
    }
  };

  return (
    <div>
      <PageHeader
        title="Auth Files"
        meta={credentials.data && `${files.length} credentials`}
        actions={
          <Button icon={showEmails ? 'eyeOff' : 'eye'} onClick={() => setShowEmails((v) => !v)}>
            {showEmails ? 'Hide emails' : 'Show emails'}
          </Button>
        }
      />
      <p className={s.help}>{PRIORITY_TIER_HELP}</p>

      {credentials.error && <div className={s.error}>Could not load credentials: {credentials.error}</div>}
      <section className={s.card}>
        {!credentials.data ? (
          !credentials.error && <Spinner />
        ) : files.length === 0 ? (
          <Empty title="No credentials">Add an account from OAuth Login and it appears here.</Empty>
        ) : (
          <table className={s.table}>
            <thead>
              <tr>
                <th>Name</th>
                <th>Provider</th>
                <th>Account</th>
                <th>Status</th>
                <th>Priority tier</th>
              </tr>
            </thead>
            <tbody>
              {files.map((file) => {
                const provider = String(file.provider || file.type || '');
                const account = file.email || file.projectId || '';
                const tier = resolvePriorityTier(file.priority);
                return (
                  <tr key={file.name}>
                    <td className={s.name} title={file.name}>
                      {file.name}
                    </td>
                    <td>
                      <span className={s.provider}>
                        <ProviderIcon type={provider} size={16} />
                        {providerMeta(provider).label}
                      </span>
                    </td>
                    <td className={s.account} title={showEmails ? account : undefined}>
                      {account ? (showEmails ? account : maskEmail(account)) : '—'}
                    </td>
                    <td>
                      {file.disabled ? <Badge>Disabled</Badge> : <Badge tone="success">Enabled</Badge>}
                    </td>
                    <td>
                      <span className={s.tier}>
                        <Segmented<PriorityTierId | 'custom'>
                          options={TIER_OPTIONS}
                          value={tier.kind === 'tier' ? tier.id : 'custom'}
                          onChange={(id) => id !== 'custom' && saving === null && void setTier(file.name, id)}
                        />
                        {tier.kind === 'custom' && <span className={s.custom}>{priorityTierLabel(tier)}</span>}
                        {saving === file.name && <Spinner size={12} />}
                      </span>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </section>
    </div>
  );
}

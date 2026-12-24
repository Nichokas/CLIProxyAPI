import { useState, type FormEvent } from 'react';
import { kiroApi } from '@/services/api';
import { getErrorMessage } from '@/utils/helpers';
import { Button, Input, Modal } from '~/components/ui';
import { notify } from '~/components/Toasts';
import { Alert, FlowTitle, SuccessView } from './FlowParts';
import s from './Flow.module.css';

interface ImportResult {
  email?: string;
  models?: number;
  authFile?: string;
}

/** Kiro: add an API key (`ksk_...`); the backend checks it by listing its models (`POST /oauth/import?provider=kiro`). */
export function KiroModal({
  onClose,
  onImported,
  onViewCredentials,
}: {
  onClose: () => void;
  onImported: () => void;
  onViewCredentials: () => void;
}) {
  const [apiKey, setApiKey] = useState('');
  const [email, setEmail] = useState('');
  const [profileArn, setProfileArn] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [result, setResult] = useState<ImportResult>();

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const key = apiKey.trim();
    if (!key || loading) return;
    setLoading(true);
    setError('');
    try {
      const res = await kiroApi.importAPIKey({
        api_key: key,
        email: email.trim() || undefined,
        profile_arn: profileArn.trim() || undefined,
      });
      setResult({ email: res.email, models: res.models, authFile: res['auth-file'] });
      notify('Kiro API key added', 'success');
      onImported();
    } catch (err) {
      setError(getErrorMessage(err, 'Could not add the key'));
    } finally {
      setLoading(false);
    }
  };

  const facts = result
    ? [
        ['Email', result.email],
        ['Models', result.models === undefined ? undefined : String(result.models)],
        ['Saved as', result.authFile],
      ].filter((row): row is [string, string] => Boolean(row[1]))
    : [];

  return (
    <Modal title={<FlowTitle icon={{ type: 'kiro' }} title="Add Kiro API key" caption="API key" />} onClose={onClose}>
      {result ? (
        <SuccessView
          title="API key saved"
          hint={
            facts.length > 0 && (
              <dl className={s.facts}>
                {facts.map(([label, value]) => (
                  <div key={label} className={s.fact}>
                    <dt>{label}</dt>
                    <dd>{value}</dd>
                  </div>
                ))}
              </dl>
            )
          }
        >
          <Button onClick={onViewCredentials}>View auth files</Button>
          <Button
            variant="primary"
            onClick={() => {
              setResult(undefined);
              setApiKey('');
              setEmail('');
              setProfileArn('');
            }}
          >
            Add another
          </Button>
        </SuccessView>
      ) : (
        <form className={s.stack} onSubmit={(event) => void submit(event)}>
          <label className={s.field}>
            <span className={s.label}>API key</span>
            <Input
              type="password"
              autoComplete="off"
              required
              value={apiKey}
              onChange={(event) => setApiKey(event.target.value)}
              placeholder="ksk_…"
              spellCheck={false}
            />
          </label>
          <label className={s.field}>
            <span className={s.label}>Email</span>
            <Input
              type="email"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              placeholder="Optional"
              spellCheck={false}
            />
            <span className={s.hint}>
              Labels the credential and names its file. Adding a key with an email already in use replaces that key.
            </span>
          </label>
          <label className={s.field}>
            <span className={s.label}>Profile ARN</span>
            <Input
              value={profileArn}
              onChange={(event) => setProfileArn(event.target.value)}
              placeholder="Optional"
              spellCheck={false}
            />
            <span className={s.hint}>Leave empty unless the Kiro profile is outside us-east-1.</span>
          </label>
          {error && <Alert>{error}</Alert>}
          <div>
            <Button type="submit" variant="primary" disabled={!apiKey.trim() || loading}>
              {loading ? 'Checking key…' : 'Add API key'}
            </Button>
          </div>
        </form>
      )}
    </Modal>
  );
}

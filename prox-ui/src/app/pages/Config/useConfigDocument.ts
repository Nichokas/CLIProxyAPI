import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { parse, parseDocument } from 'yaml';
import { apiClient, configApi, configFileApi } from '@/services/api';
import { useConfigStore } from '@/stores';
import { notify } from '~/components/Toasts';
import { errorMessage } from '~/lib/resource';
import { lineDiff, type LineDiff } from './diff';
import {
  FIELDS,
  REQUEST_LOG_ID,
  applyOverrides,
  buildPatch,
  normalizeYaml,
  readSetting,
  type Overrides,
  type SettingValue,
} from './settings';

export type View = 'settings' | 'yaml';
type Encoding = 'utf-8' | 'utf-16le' | 'utf-16be';

/** The last read of config.yaml. `text` is LF-normalized, as CodeMirror edits it. */
type Snapshot = { text: string; etag: string | null; encoding: Encoding; eol: '\n' | '\r\n' };

/** `before` / `after` are the texts the diff compares. */
export type Preview = { diff: LineDiff; before: string; after: string; serverChanged: boolean } & (
  | { view: 'settings'; overrides: Overrides; revision: number }
  | { view: 'yaml'; draft: string; snapshot: Snapshot }
);

async function readSnapshot(): Promise<Snapshot> {
  const { yaml, etag, encoding } = await configFileApi.fetchConfigYamlSnapshot();
  return {
    text: yaml.replace(/\r\n/g, '\n'),
    etag,
    encoding,
    eol: yaml.includes('\r\n') ? '\r\n' : '\n',
  };
}

const status = (error: unknown) =>
  error && typeof error === 'object' && 'status' in error ? error.status : undefined;

function parseConfig(text: string): { value: unknown; error: string | null } {
  try {
    return { value: parse(text), error: null };
  } catch (error) {
    return { value: null, error: errorMessage(error) };
  }
}

/** True when a save flips a setting that only takes effect after a server restart. */
function needsRestart(before: string, after: string): boolean {
  const a = parseConfig(before).value;
  const b = parseConfig(after).value;
  return FIELDS.some((f) => f.restart && readSetting(a, f) !== readSetting(b, f));
}

async function refreshConfigStore() {
  const store = useConfigStore.getState();
  store.clearCache();
  try {
    await store.fetchConfig(true);
  } catch {
    // Other pages refetch on demand; the save itself already succeeded.
  }
}

export function useConfigDocument(view: View) {
  const [base, setBase] = useState<Snapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [draft, setDraft] = useState('');
  const [overrides, setOverrides] = useState<Overrides>({});
  const [preview, setPreview] = useState<Preview | null>(null);
  const [busy, setBusy] = useState(false);
  const loadId = useRef(0);

  const parsed = useMemo(() => (base ? parseConfig(base.text) : null), [base]);
  const yamlDirty = base !== null && draft !== base.text;
  const settingsDirty = Object.keys(overrides).length > 0;
  const dirty = view === 'yaml' ? yamlDirty : settingsDirty;

  const load = useCallback(async () => {
    const id = ++loadId.current;
    setLoading(true);
    try {
      const snapshot = await readSnapshot();
      if (id !== loadId.current) return;
      setBase(snapshot);
      setDraft(snapshot.text);
      setOverrides({});
      setLoadError(null);
    } catch (error) {
      if (id === loadId.current) setLoadError(errorMessage(error));
    } finally {
      if (id === loadId.current) setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    return () => {
      loadId.current++;
    };
  }, [load]);

  // The topbar refresh reloads the file, but never throws away an edit.
  const dirtyRef = useRef(false);
  dirtyRef.current = yamlDirty || settingsDirty;
  useEffect(() => {
    const onRefresh = () => {
      if (dirtyRef.current) notify('Save or discard your changes before reloading', 'warning');
      else void load();
    };
    window.addEventListener('prox:refresh', onRefresh);
    return () => window.removeEventListener('prox:refresh', onRefresh);
  }, [load]);

  const valueOf = useCallback(
    (id: string): SettingValue => {
      if (id in overrides) return overrides[id];
      const field = FIELDS.find((f) => f.id === id)!;
      return readSetting(parsed?.value, field);
    },
    [overrides, parsed]
  );

  const setSetting = useCallback(
    (id: string, value: SettingValue) => {
      const field = FIELDS.find((f) => f.id === id)!;
      const original = readSetting(parsed?.value, field);
      setOverrides((current) => {
        const next = { ...current };
        if (value === original) delete next[id];
        else next[id] = value;
        return next;
      });
    },
    [parsed]
  );

  const discard = useCallback(() => {
    if (view === 'yaml' && base) setDraft(base.text);
    else setOverrides({});
  }, [base, view]);

  /** Read the latest file and show what Save will change. */
  const review = useCallback(async () => {
    if (!base || busy) return;
    setBusy(true);
    try {
      if (view === 'yaml') {
        const doc = parseDocument(draft);
        const problem = doc.errors[0];
        if (problem) {
          notify(`YAML error: ${problem.message.split('\n')[0]}`, 'error');
          return;
        }
        const latest = await readSnapshot();
        if (!latest.etag) {
          notify('The server sent no ETag for config.yaml, so full-file saves are blocked', 'error');
          return;
        }
        setPreview({
          view,
          draft,
          snapshot: latest,
          serverChanged: latest.text !== base.text,
          before: latest.text,
          after: draft,
          diff: lineDiff(latest.text, draft),
        });
      } else {
        const revision = apiClient.getConnectionRevision();
        const latest = await readSnapshot();
        const before = normalizeYaml(latest.text);
        const after = applyOverrides(latest.text, overrides);
        if (before === after) {
          notify('The server already has these values', 'info');
          setBase(latest);
          setDraft(latest.text);
          setOverrides({});
          return;
        }
        setPreview({
          view,
          overrides,
          revision,
          serverChanged: latest.text !== base.text,
          before,
          after,
          diff: lineDiff(before, after),
        });
      }
    } catch (error) {
      notify(`Could not read config.yaml: ${errorMessage(error)}`, 'error');
    } finally {
      setBusy(false);
    }
  }, [base, busy, draft, overrides, view]);

  const confirmSave = useCallback(async () => {
    if (!preview || busy) return;
    setBusy(true);
    try {
      if (preview.view === 'yaml') {
        const { snapshot } = preview;
        const body = snapshot.eol === '\r\n' ? preview.draft.replace(/\n/g, '\r\n') : preview.draft;
        await configFileApi.saveConfigYaml(body, snapshot.etag, snapshot.encoding);
      } else {
        // Field writes are not a transaction; never write into a different connection.
        const checkConnection = () => {
          if (apiClient.getConnectionRevision() !== preview.revision) {
            throw new Error('The management connection changed while saving');
          }
        };
        const patch = buildPatch(preview.overrides);
        checkConnection();
        if (Object.keys(patch).length) await apiClient.patch('/config', patch);
        if (REQUEST_LOG_ID in preview.overrides) {
          checkConnection();
          await configApi.updateRequestLog(Boolean(preview.overrides[REQUEST_LOG_ID]));
        }
      }
      const restart = needsRestart(preview.before, preview.after);
      setPreview(null);
      notify('Configuration saved', 'success');
      if (restart) notify('Restart the server for commercial mode to take effect', 'warning');
      await load();
      await refreshConfigStore();
    } catch (error) {
      if (preview.view === 'yaml' && status(error) === 412) {
        notify('config.yaml changed on the server. Review the new diff.', 'warning');
        setPreview(null);
        setBusy(false);
        await review();
        return;
      }
      notify(`Save failed: ${errorMessage(error)}`, 'error');
      setPreview(null);
      if (preview.view === 'settings') {
        // Part of the patch may have landed: re-read, then keep the intended values as edits.
        const intended = preview.overrides;
        await load();
        setOverrides(intended);
      }
    } finally {
      setBusy(false);
    }
  }, [busy, load, preview, review]);

  return {
    base,
    loading,
    loadError,
    parseError: parsed?.error ?? null,
    draft,
    setDraft,
    overrides,
    valueOf,
    setSetting,
    dirty,
    yamlDirty,
    settingsDirty,
    discard,
    reload: load,
    review,
    preview,
    closePreview: () => setPreview(null),
    confirmSave,
    busy,
  };
}

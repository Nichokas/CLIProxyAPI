import { useEffect, useMemo, useReducer, useState } from 'react';
import { authFilesApi } from '@/services/api';
import { connectionRevision } from '~/lib/resource';

const CONCURRENCY = 4;
const empty: Record<string, string[]> = Object.create(null);

export function useServedModels(names: readonly string[]) {
  const revision = connectionRevision();
  const unique = [...new Set(names)].sort();
  const key = JSON.stringify(unique);
  const [generation, refresh] = useReducer((value: number) => value + 1, 0);
  const batch = useMemo(() => ({ revision, key, generation }), [revision, key, generation]);
  const [results, setResults] = useState<{ batch: typeof batch; byFile: Record<string, string[]>; failed: number }>();

  useEffect(() => {
    const files: string[] = JSON.parse(batch.key);
    const queue = files.values();
    const byFile: Record<string, string[]> = Object.create(null);
    let failed = 0;
    let active = true;
    const current = () => active && batch.revision === connectionRevision();
    const worker = async () => {
      for (const name of queue) {
        if (!current()) return;
        try {
          const list = await authFilesApi.getModelsForAuthFile(name);
          byFile[name] = list.map((model) => model.id).filter(Boolean);
        } catch {
          failed++;
        }
        if (!current()) return;
        setResults({ batch, byFile: Object.assign(Object.create(null), byFile), failed });
      }
    };
    const count = Math.min(CONCURRENCY, files.length);
    for (let index = 0; index < count; index++) void worker();
    window.addEventListener('prox:refresh', refresh);
    return () => {
      active = false;
      window.removeEventListener('prox:refresh', refresh);
    };
  }, [batch]);

  const { byFile, failed } = results?.batch === batch ? results : { byFile: empty, failed: 0 };
  return { byFile, loading: Object.keys(byFile).length + failed < unique.length, failed, refresh };
}

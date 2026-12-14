'use client';
import { useCallback, useEffect, useRef, useState } from 'react';
import { sessionSnapshot } from './client';
import { Latest } from './latest';
import { useInvalidation } from './live';

// Keep successful data during refresh. Changing identity unmounts consumers via their key.
export type Initial<T> = { data: T } | { error: true };
export function useResource<T>(loadData: () => Promise<T>, tags: string[], initial?: Initial<T>) {
  if (typeof window !== 'undefined') initial = sessionSnapshot(initial) ?? undefined;
  const seededLoader = useRef(initial ? loadData : undefined);
  const [data, setData] = useState<T | undefined>(
    initial && 'data' in initial ? initial.data : undefined,
  );
  const [loading, setLoading] = useState(!initial);
  const [error, setError] = useState(!!initial && 'error' in initial);
  const latest = useRef(new Latest());
  const load = useCallback(async () => {
    const generation = latest.current.begin();
    setLoading(true);
    setError(false);
    try {
      const result = await loadData();
      if (latest.current.isCurrent(generation)) setData(result);
    } catch {
      if (latest.current.isCurrent(generation)) setError(true);
    } finally {
      if (latest.current.isCurrent(generation)) setLoading(false);
    }
  }, [loadData]);
  useInvalidation(
    tags,
    () => void load(),
    () => {
      latest.current.invalidate();
      setData(undefined);
      setError(false);
    },
  );
  useEffect(() => {
    if (seededLoader.current !== loadData) {
      seededLoader.current = undefined;
      void load();
    }
    const state = latest.current;
    return () => state.invalidate();
  }, [load, loadData]);
  return { data, loading, error, reload: load };
}

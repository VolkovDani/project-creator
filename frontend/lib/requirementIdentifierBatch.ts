type Identifier = { id: string; identifier?: string | null };

// Calls made during the same render commit share one project-scoped batch.
export function batchRequirementIdentifiers(
  fetchIds: (ids: string[]) => Promise<Identifier[]>,
  limit = 100,
) {
  let ids = new Set<string>();
  let pending: Promise<Map<string, string>> | undefined;
  return (requested: string[]) => {
    for (const id of requested) ids.add(id);
    pending ??= Promise.resolve().then(async () => {
      const batch = [...ids].sort();
      ids = new Set();
      pending = undefined;
      const labels = new Map<string, string>();
      for (let offset = 0; offset < batch.length; offset += limit) {
        const rows = await fetchIds(batch.slice(offset, offset + limit));
        for (const { id, identifier } of rows) {
          if (identifier) labels.set(id, identifier);
        }
      }
      return labels;
    });
    return pending;
  };
}

// 0.4: what 0.3 saved in the browser under Spanish keys (a wall's theme and language, sort orders…) is read once and moved to the English keys.
export type Moves = Record<string, { to: string; value?: (v: string) => string }>;

/** A key ending in «.» or «:» is a prefix: every key under it moves. The new key wins if both exist; the old one always goes. */
export function migrateStorage(s: Storage | undefined, moves: Moves) {
  try {
    if (!s) return;
    const keys = Array.from({ length: s.length }, (_, i) => s.key(i)).filter((k): k is string => k !== null);
    for (const [old, { to, value }] of Object.entries(moves)) {
      const prefix = /[.:]$/.test(old);
      for (const k of keys.filter((k) => (prefix ? k.startsWith(old) : k === old))) {
        const v = s.getItem(k);
        const nk = to + k.slice(old.length);
        if (v !== null && s.getItem(nk) === null) s.setItem(nk, value ? value(v) : v);
        s.removeItem(k);
      }
    }
  } catch { /* no storage, or full: the app starts from its defaults */ }
}

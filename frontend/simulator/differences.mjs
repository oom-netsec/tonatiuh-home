// Diferencia por líneas (subsecuencia común más larga) con la forma de `Comparacion` del contrato.
export function differences(na, nb, a, b) {
  const L = Array.from({ length: a.length + 1 }, () => new Uint16Array(b.length + 1));
  for (let i = a.length - 1; i >= 0; i--) for (let j = b.length - 1; j >= 0; j--) L[i][j] = a[i] === b[j] ? L[i + 1][j + 1] + 1 : Math.max(L[i + 1][j], L[i][j + 1]);
  const rows = [], account = { changes: 0, removes: 0, adds: 0 };
  let i = 0, j = 0, q = [], g = [];
  const empty = () => {
    for (let k = 0; k < Math.max(q.length, g.length); k++) {
      const t = k < q.length && k < g.length ? 'change' : k < q.length ? 'remove' : 'add';
      account[{ change: 'changes', remove: 'removes', add: 'adds' }[t]]++;
      rows.push({ t, a: q[k] === undefined ? null : a[q[k]], b: g[k] === undefined ? null : b[g[k]], na: q[k] === undefined ? null : q[k] + 1, nb: g[k] === undefined ? null : g[k] + 1 });
    }
    q = []; g = [];
  };
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) { empty(); rows.push({ t: 'same', a: a[i], b: b[j], na: ++i, nb: ++j }); }
    else if (j >= b.length || (i < a.length && L[i + 1][j] >= L[i][j + 1])) q.push(i++);
    else g.push(j++);
  }
  empty();
  return { a: na, b: nb, account, rows };
}

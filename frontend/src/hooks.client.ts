// 0.3's Spanish addresses (bookmarks, walls already paired at /pared#llave=…): before the app starts, go to the 0.4 address, with
// its query and fragment. The wall still reads the 0.3 «#llave=».
import { newPath } from '#lib/old-paths';

export const init = () => {
  const n = newPath(location.pathname);
  if (n) location.replace(n + location.search + location.hash);
};

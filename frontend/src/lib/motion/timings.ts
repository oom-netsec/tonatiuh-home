// A single set of timings. The same ones app.css uses (--ease, --medium, --slow).
export const WEIGHT = 'cubic-bezier(0.22, 0.8, 0.2, 1)';
export const PIECE = 420; // how long a piece takes to arrive
export const STEP = 34; // between one piece and the next
export const LAST = 250; // none starts later: 250 + 420 < 700 ms, all readable
export const LEAVE_MS = 80; // on Plus and 3D, the time left for the outgoing page
export const STROKE = 620; // an arriving chart or number
export const ALREADY_SEEN = 0.5; // returning to a page takes half
export const TRIP = 420;
export const CURTAIN = 520; // the screen opening on entry

import type es from '../es/cameras';
import type { Translation } from '../types';

export default {
  video: 'Video from {name}',
  requestingVideo: 'Requesting video…',
  videoDropped: 'The video dropped. ',
  requestingAgain: 'Requesting it again…',
  noVideoArrivedStill: 'No video arrived; still trying',
  retry: 'Retry',
  viewLarge: 'Enlarge {name}',
  lastFrame: 'Last frame {lastImage}',
  noMse: 'no MSE',
  cameras: 'Cameras',
  camerasLive: { one: '{n} camera live of {total}', other: '{n} cameras live of {total}' },
  allLive: 'All live',
  turnThemAll: 'Turn them all on',
  noCamerasInventory: 'There are no cameras in the inventory.',
  camera: 'Camera',
  previousCamera: 'Previous camera',
  nextCamera: 'Next camera',
  fullScreen: 'Full screen',
  close: 'Close',
  waitingTurnVideosOnce: 'Waiting its turn: {n} videos at once',
} as const satisfies Translation<typeof es>;

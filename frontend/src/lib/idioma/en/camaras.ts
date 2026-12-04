import type es from '../es/camaras';
import type { Traduccion } from '../tipos';

export default {
  video: 'Video from {nombre}',
  pidiendoVideo: 'Requesting video…',
  cortoVideo: 'The video dropped. ',
  volviendoPedirlo: 'Requesting it again…',
  llegoVideoSigueIntentando: 'No video arrived; still trying',
  reintentar: 'Retry',
  verGrande: 'Enlarge {nombre}',
  ultimaImagen: 'Last frame {ultimaImagen}',
  sinMse: 'no MSE',
  camaras: 'Cameras',
  camarasViendo: { one: '{n} camera live of {total}', other: '{n} cameras live of {total}' },
  todasVivo: 'All live',
  encenderTodas: 'Turn them all on',
  hayCamarasInventario: 'There are no cameras in the inventory.',
  camara: 'Camera',
  camaraAnterior: 'Previous camera',
  camaraSiguiente: 'Next camera',
  pantallaCompleta: 'Full screen',
  cerrar: 'Close',
  esperaTurno: 'Waiting its turn: {n} videos at once',
} as const satisfies Traduccion<typeof es>;

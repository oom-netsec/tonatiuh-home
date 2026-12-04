// Plantillas de puerto (contrato 1.7): cerradas, como las acciones.
import type { E } from '#lib/api/cliente';
import { conSw } from './switches';
export type Plantilla = E['PlantillaPuerto']['id'];
export const PLANTILLAS: readonly Plantilla[] = ['ap', 'pc'];
export const rutaPlantilla = (puerto: string, plantilla: string, sw?: string) => conSw('/red/switch/plantilla', { puerto, plantilla }, sw);

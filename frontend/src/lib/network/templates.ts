// Plantillas de puerto: cerradas, como las acciones.
import type { E } from '#lib/api/client';
import { withSw } from './switches';
export type Template = E['PortTemplate']['id'];
export const TEMPLATES: readonly Template[] = ['ap', 'pc'];
export const templatePath = (port: string, template: string, sw?: string) => withSw('/network/switch/template', { port, template }, sw);

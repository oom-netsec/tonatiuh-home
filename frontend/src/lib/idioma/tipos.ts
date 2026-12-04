/** Un mensaje: texto con {datos}, o dos formas si cuenta algo ({n} va con formato del idioma). */
export type Mensaje = string | { readonly one: string; readonly other: string };
export type Seccion = Readonly<Record<string, Mensaje>>;
/** Lo que un catálogo en otro idioma debe traer: las mismas claves, con la misma forma. */
export type Traduccion<S> = { readonly [K in keyof S]: S[K] extends string ? string : { readonly one: string; readonly other: string } };

type Huecos<S extends string> = S extends `${string}{${infer P}}${infer R}` ? P | Huecos<R> : never;
type De<M> = M extends string ? Huecos<M> : M extends { one: infer A extends string; other: infer B extends string } ? Huecos<A> | Huecos<B> | 'n' : never;
export type Datos<M> = [De<M>] extends [never] ? [] : [{ readonly [P in De<M>]: P extends 'n' ? number | string : string | number | null | undefined }];

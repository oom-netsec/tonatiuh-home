/** Un mensaje: texto con {datos}, o dos formas si cuenta algo ({n} va con formato del idioma). */
export type Message = string | { readonly one: string; readonly other: string };
export type Section = Readonly<Record<string, Message>>;
/** Lo que un catálogo en otro idioma debe traer: las mismas claves, con la misma forma. */
export type Translation<S> = { readonly [K in keyof S]: S[K] extends string ? string : { readonly one: string; readonly other: string } };

type Gaps<S extends string> = S extends `${string}{${infer P}}${infer R}` ? P | Gaps<R> : never;
type De<M> = M extends string ? Gaps<M> : M extends { one: infer A extends string; other: infer B extends string } ? Gaps<A> | Gaps<B> | 'n' : never;
export type Data<M> = [De<M>] extends [never] ? [] : [{ readonly [P in De<M>]: P extends 'n' ? number | string : string | number | null | undefined }];

import js from '@eslint/js';
import globals from 'globals';
import svelte from 'eslint-plugin-svelte';
import ts from 'typescript-eslint';

export default ts.config(
  { ignores: ['build/', '.svelte-kit/', 'node_modules/', 'src/lib/generado/', 'test-results/', 'playwright-report/', 'static/'] },
  js.configs.recommended,
  ...ts.configs.recommended,
  ...svelte.configs.recommended,
  { languageOptions: { globals: { ...globals.browser, ...globals.node } } },
  { files: ['**/*.svelte', '**/*.svelte.ts'], languageOptions: { parserOptions: { parser: ts.parser } } },
  {
    rules: {
      // Se sirve siempre desde la raíz: las rutas van tal cual.
      'svelte/no-navigation-without-resolve': 'off',
      // Los Map/Set locales de cálculo no son estado.
      'svelte/no-useless-children-snippet': 'off', // Cargar recibe {#snippet children(datos)}; sin parámetro se conserva la misma forma
      'svelte/prefer-svelte-reactivity': 'off',
      '@typescript-eslint/no-unused-vars': ['error', { argsIgnorePattern: '^_', varsIgnorePattern: '^_' }],
    },
  },
  { files: ['pruebas/**'], rules: { '@typescript-eslint/no-explicit-any': 'off' } },
);

<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { page } from '$app/state';
  import Icon from '#lib/components/Icon.svelte';
</script>

<section>
  <h1>{page.status === 404 ? tr('common.pageDoesntExist') : tr('common.somethingBroke')}</h1>
  <hr class="horizon" />
  <p class="dim">{page.status === 404 ? tr('common.addressDoesntLeadAnywhere') : tr('common.interfaceFailedOpenView')}</p>
  <a class="button main" href="/"><Icon n="home" t={18} /> {tr('common.goHome')}</a>
</section>

<style>
  section { display: grid; gap: 1.4rem; justify-items: start; padding: 16vh 0 0; max-width: 36rem; }
  hr { width: 100%; }
</style>

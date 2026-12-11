<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { session } from '#lib/state/session.svelte';
  import { date } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import NumberText from '#lib/components/Number.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = use('about', () => request(api.GET('/settings/about')));
  const theme = $derived(session.data?.preferences.theme ?? 'gold');
</script>

<Title title={tr('settings.about')} />
<div class="two">
  <img src="/brand/sol-{theme}.svg" alt="" width="260" height="260" />
  <div>
    <img class="word" src="/brand/tonatiuh-word-{theme}.svg" alt={tr('settings.tonatiuh')} />
    <Load {r} shape="figures">{#snippet children(a)}
      <dl class="figures"><div><dt>{tr('settings.platformMemory')}</dt><dd><NumberText v={a.memoryMb} u="MB" metal /></dd></div><div><dt>{tr('settings.cpu')}</dt><dd><NumberText v={a.cpuPct} d={1} u="%" /></dd></div></dl>
      <dl class="data"><div><dt>{tr('settings.version')}</dt><dd class="mono">{a.version}</dd></div><div><dt>{tr('settings.built')}</dt><dd class="mono">{a.commit}</dd></div><div><dt>{tr('settings.contract')}</dt><dd class="mono">{a.contract}</dd></div>{#if a.since}<div><dt>{tr('settings.runningSince')}</dt><dd>{date(a.since)}</dd></div>{/if}</dl>
      <!-- What the laptop left noted; Release writes it untranslated. Nothing is installed from here. -->
      {#if !a.available}<p class="dim laptop">{tr('settings.laptopHasNotReported')}</p>
      {:else if !a.available.new}<p class="dim laptop">{tr('settings.nothingNewLaptopHas', { version: a.available.version })}</p>
      {:else}{@const v = a.available}
        <section class="new" aria-labelledby="h-nueva">
          <h2 id="h-nueva">{tr('settings.newVersionAvailable')}</h2>
          <p class="v-number mono">{v.version}</p>
          <p class="dim">{tr('settings.readyLaptopSinceBuilt', { date: date(v.prepared), commit: v.commit, contract: v.contract })}</p>
          {#if v.changes.length}<h3 id="h-cambios">{tr('settings.whatChanges')}</h3><ul aria-labelledby="h-cambios" lang="es">{#each v.changes as c, i (i)}<li>{c}</li>{/each}</ul>{/if}
          {#if v.steps.length}<h3 id="h-pasos">{tr('settings.manualSteps')}</h3><ol aria-labelledby="h-pasos" lang="es">{#each v.steps as c, i (i)}<li>{c}</li>{/each}</ol>{/if}
          <p class="laptop">{tr('settings.installedLaptopDesplegarSh')}</p>
        </section>
      {/if}
    {/snippet}</Load>
    <p class="dim">{tr('settings.oxaniumInterJetbrainsMono')}</p>
  </div>
</div>

<style>
  .two { display: grid; grid-template-columns: auto minmax(0, 40rem); gap: 2rem clamp(2rem, 6vw, 7rem); align-items: center; padding: 2rem 0; } .word { width: min(22rem, 100%); margin-bottom: 2rem; }
  .figures { display: flex; gap: 3rem; align-items: flex-end; margin: 0 0 1.4rem; } dt { color: var(--t2); font-size: 0.88rem; } dd { margin: 0; } .figures dd { display: flex; font-size: 1.8rem; line-height: 1.2; } .figures div:first-child dd { font-size: 3.2rem; font-weight: 300; line-height: 1.1; } .data div { display: flex; justify-content: space-between; padding: 0.7rem 0; border-bottom: 1px solid var(--edge); }
  .laptop { margin-top: 1.4rem; } .new { margin-top: 2rem; padding: 1.4rem 1.6rem; border: 1px solid var(--metal); border-radius: var(--cut); corner-shape: bevel; background: var(--veil); } .new h2 { margin-bottom: 0.4rem; } .new h3 { margin: 1.2rem 0 0.4rem; font-size: 1rem; } .new ul, .new ol { margin: 0; padding-left: 1.3rem; display: grid; gap: 0.35rem; } .v-number { font-size: 2rem; margin: 0 0 0.3rem; }
  @media (max-width: 800px) { .two { grid-template-columns: minmax(0, 1fr); } .two > img { width: 9rem; height: 9rem; } }
</style>

<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { refresh, use } from '#lib/state/resource.svelte';
  import { useDevices } from '#lib/state/readings';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { progress } from '#lib/state/progress.svelte';
  import { live } from '#lib/state/live.svelte';
  import { duration, ago, hour, caps, moment, num } from '#lib/format';
  import { value } from '#lib/language/values';
  import Load from '#lib/components/Load.svelte';
  import State from '#lib/components/State.svelte';
  import PcChart from '#lib/devices/PcChart.svelte';
  import Cover from '#lib/devices/Cover.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import NumberText from '#lib/components/Number.svelte';
  import Title from '#lib/components/Title.svelte';

  const rBambu = use('bambu', () => request(api.GET('/devices/bambu')), 'bambu');
  const rHp = use('printer', () => request(api.GET('/devices/printer')));
  const rPc = use('computers', () => request(api.GET('/devices/computers')), 'computers');
  const rRouter = use('router', () => request(api.GET('/devices/router')));
  const eq = useDevices();
  const name = (id: string) => eq.data?.find((e) => e.id === id)?.name ?? tr('devices.device2');
  const b = $derived(live.bambu ?? rBambu.data);
  async function light(on: boolean) {
    try {
      await progress.send(tr('common.lightTask', { name: b ? name(b.device) : '' }), request(api.PUT('/devices/bambu/light', { body: { on } })));
      if (b) live.bambu = { ...b, light: on };
    } catch (f) { setTimeout(() => { if (!(f instanceof Failure && progress.alreadySaid(f.message))) ui.failed(f); }, 400); } // el evento de su final puede llegar un instante después
  }
  // Una computadora apagada no es una falla: se dice que no reporta y desde cuándo. Manda cada minuto; 10 sin nada ya es silencio.
  const reports = (read: string | null) => !!read && Date.now() - new Date(read).getTime() < 6e5;
  function silence(e: E['Device'], read: string | null) {
    const s = live.states.get(e.id) ?? e.state, view = e.interfaces.map((i) => i.view).filter((v) => v !== null).sort().at(-1) ?? null;
    const away = s === 'ok' || s === 'warning' ? null : (live.sinceOf(e) ?? view), when = (c: string) => `${whenSince(c)} (${ago(c)})`;
    return [read ? tr('devices.hasntReportedSince', { read: when(read) }) : tr('devices.notReporting'), away ? tr('devices.offNotNetworkSince', { away: when(away) }) : s === 'ok' || s === 'warning' ? tr('devices.networkButReaderIsnt') : view ? tr('devices.wasSeenNetwork', { view: ago(view) }) : ''];
  }
  const whenSince = (c: string) => { const m = moment(c); return m.includes(',') ? tr('devices.day', { m }) : tr('devices.hour', { m }); };
  $effect(() => live.al('state', (d) => { if (rPc.data?.some((c) => c.device === d.device)) { refresh('inventory'); refresh('computers'); } }));
  const INK: Record<string, string> = { black: '#5d5a58', cyan: '#3fa3b8', magenta: '#b8487f', yellow: '#d9bd3c' };
</script>

{#snippet silent(e: E['Device'], read: string | null)}{@const [a, b] = silence(e, read)}<div class="silent" role="status"><p>{a}</p><p class="dim">{b} <button class="link" onclick={rPc.load}>{tr('devices.readAgain')}</button></p></div>{/snippet}
<Title title={tr('devices.appliances')}>
  {#snippet actions()}{#if session.can('setConnectorBlock')}<a class="button main" href="/devices/connectors/add">{tr('devices.addDevice2')}</a>{/if}{/snippet}
</Title>

<Load r={rBambu}>
  {#snippet children()}
    {#if b}
      <section class="bambu">
        <div class="progress">
          <svg data-grows="gira" viewBox="0 0 200 200" aria-hidden="true"><circle class="rail" cx="100" cy="100" r="92" /><circle class="goes" cx="100" cy="100" r="92" pathLength="100" stroke-dasharray="{b.progress ?? 0} 100" /></svg>
          <div><NumberText v={b.progress} u="%" metal /><span class="dim">{b.layer != null ? tr('devices.layer', { layer: b.layer, layers: b.layers }) : ''}</span></div>
        </div>
        <div class="what">
          <p class="dim">{name(b.device)}</p>
          <h2>{b.task ?? caps(value(b.state))}</h2>
          <p>{caps(value(b.state))}{b.remainingS ? tr('devices.leftDone', { missing: duration(b.remainingS / 60), hour: hour(b.ends) }) : ''}</p>
          <dl class="temps">
            {#if b.nozzle}<div><dt>{tr('devices.nozzle')}</dt><dd><NumberText v={b.nozzle.current} u={tr('devices.c', { target: num(b.nozzle.target) })} /></dd></div>{/if}
            {#if b.bed}<div><dt>{tr('devices.bed')}</dt><dd><NumberText v={b.bed.current} u={tr('devices.c', { target: num(b.bed.target) })} /></dd></div>{/if}
            {#if b.amsHumidity != null}<div><dt>{tr('devices.amsHumidity')}</dt><dd><NumberText v={b.amsHumidity} u={tr('devices.n5')} /></dd></div>{/if}
          </dl>
          <ul class="ams">{#each b.ams as a (a.tray)}<li class:active={a.active}><i style:background={a.color}></i><span>{a.material}</span><span class="dim-very">{tr('devices.tray', { tray: a.tray, active: a.active ? tr('devices.use') : '' })}</span></li>{/each}</ul>
          {#each b.errors as x (x)}<p class="down-t row"><Icon n="down" t={16} /> {x}</p>{/each}
          <div class="row">
            {#if b.light !== null}{#if session.can('bambuLight')}<button class="button" aria-pressed={b.light} onclick={() => light(!b.light)}><Icon n="focus" t={18} /> {b.light ? tr('devices.turnLightOff') : tr('devices.turnLight')}</button>{:else}<span class="chip"><Icon n="focus" t={16} /> {b.light ? tr('devices.light') : tr('devices.lightOff')}</span>{/if}{/if}
            <span class="dim">{tr('devices.read', { read: ago(b.read), online: b.online ? '' : tr('devices.disconnected') })}</span>
          </div>
        </div>
        {#if b.cover}<Cover task={b.task} />{/if}
      </section>
    {/if}
  {/snippet}
</Load>

<div class="rest">
  <section>
    <h2>{tr('devices.inkjetPrinter2')}</h2>
    <Load r={rHp}>{#snippet children(d)}<p class="dim">{d.online ? value(d.state) : tr('devices.offNotNetwork')}</p><ul>{#each d.inks as t (t.color)}<li class="ink"><span>{value(t.color)}</span><span class="nums" class:warning-t={(t.percentage ?? 100) < 15}>{t.percentage == null ? tr('devices.noData3') : `${t.percentage} %`}</span><i class="line"><b data-grows="x" style:transform="scaleX({(t.percentage ?? 0) / 100})" style:background={INK[t.color.toLowerCase()]}></b></i></li>{/each}</ul>{/snippet}</Load>
  </section>
  <section class="wide">
    <Load r={rPc} empty={tr('devices.noComputerReporting')}>{#snippet children(l)}{#each l as c (c.device)}{@const e = eq.data?.find((x) => x.id === c.device)}<h2>{name(c.device)}</h2>{#if !reports(c.read)}{#if e}{@render silent(e, c.read)}{/if}{:else}<dl class="temps"><div><dt>{tr('devices.cpu')}</dt><dd><NumberText v={c.cpu} u="%" /></dd></div><div><dt>{tr('devices.memory')}</dt><dd><NumberText v={c.ram} u="%" /></dd></div>{#each c.disks?.length ? c.disks : [{ name: '', pct: c.disk }] as d (d.name)}<div><dt>{tr('devices.disk', { name: d.name })}</dt><dd class:txt={d.pct == null}>{#if d.pct == null}{tr('devices.noData3')}{:else}<NumberText v={d.pct} u="%" />{/if}</dd></div>{/each}<div><dt>{tr('devices.uptime')}</dt><dd><NumberText v={c.uptimeH} u="h" /></dd></div><div><dt>{tr('devices.ssh')}</dt><dd class="txt">{c.ssh == null ? tr('devices.noData3') : c.ssh ? tr('devices.open') : tr('devices.closed')}</dd></div></dl>{/if}<PcChart device={c.device} />{/each}{/snippet}</Load>
  </section>
  <section>
    <h2>{tr('devices.tpLinkRouter')}</h2>
    <Load r={rRouter}>{#snippet children(d)}<p><State e={d.online ? 'ok' : 'down'} /></p><p class="large"><NumberText v={d.clients} u={tr('devices.clients')} /></p>{/snippet}</Load>
  </section>
</div>

<style>
  .bambu { display: grid; grid-template-columns: minmax(14rem, 21rem) 1fr auto; gap: 2rem clamp(2rem, 5vw, 5rem); align-items: center; padding-bottom: 3rem; margin-bottom: 3rem; border-bottom: 1px solid var(--filo); }
  .progress { position: relative; display: grid; place-items: center; aspect-ratio: 1; } .progress svg { position: absolute; inset: 0; rotate: -90deg; } circle { fill: none; } .rail { stroke: var(--filo); stroke-width: 2; } .goes { stroke: var(--metal); stroke-width: 3; }
  .progress div { display: grid; justify-items: center; } .progress :global(.number) { font-size: clamp(3.4rem, 5vw, 5.2rem); font-weight: 300; } .progress :global(.unit) { font-size: 1.2rem; }
  .what h2 { font-size: 2rem; font-weight: 300; margin: 0.1rem 0 0.7rem; } .what > p { margin: 0 0 0.4rem; }
  .temps { display: flex; flex-wrap: wrap; gap: 1rem 2.6rem; margin: 1.2rem 0; } dt { font-size: 0.85rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.65rem; line-height: 1.2; } .txt { font-family: var(--titulos); font-size: 1.3rem; align-items: center; }
  .ams { display: flex; flex-wrap: wrap; gap: 0.7rem 1.8rem; margin: 0 0 1.4rem; } .ams li { display: grid; grid-template-columns: auto auto; gap: 0 0.7rem; align-items: center; font-size: 0.88rem; } .ams i { grid-row: 1 / 3; width: 2rem; height: 2rem; border: 1px solid var(--filo-fuerte); } .active i { box-shadow: 0 0 0 2px #08080a, 0 0 0 3px var(--metal); } .ams .dim-very { font-size: 0.78rem; }
  .rest { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 3.2rem clamp(2rem, 4vw, 4.5rem); } .wide { grid-column: span 2; } h2 { margin-bottom: 0.6rem; }
  .ink { display: flex; flex-wrap: wrap; justify-content: space-between; padding: 0.55rem 0; } .line { width: 100%; height: 3px; margin-top: 0.4rem; background: var(--filo); overflow: hidden; } .line b { display: block; height: 100%; transform-origin: left; }
  .silent { margin: 0.8rem 0 1.6rem; } .silent p { margin: 0 0 0.3rem; }
  .large { font-size: 2.6rem; }
  @media (max-width: 980px) { .bambu { grid-template-columns: 1fr; justify-items: start; } .progress { width: min(18rem, 70vw); } .rest { grid-template-columns: minmax(0, 1fr); } .wide { grid-column: auto; } }
</style>

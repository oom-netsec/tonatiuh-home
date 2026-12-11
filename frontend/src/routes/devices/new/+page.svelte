<script lang="ts">
  // Guided add: what it is → what it's called → where it is → how it's monitored → review. You can go back without losing anything.
  import { tr } from '#lib/language/language.svelte';
  import { goto } from '$app/navigation';
  import Letters from '#lib/motion/Letters.svelte';
  import { page } from '$app/state';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { refresh } from '#lib/state/resource.svelte';
  import { useCatalogs, useDevices, usePending, useSwitch } from '#lib/state/readings';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { ago, ipUtil, type as typeName } from '#lib/format';
  import { FLOORS } from '#lib/home/iso';
  import Icon from '#lib/components/Icon.svelte';
  import RoleFields from '#lib/devices/RoleFields.svelte';
  import VideoFields from '#lib/devices/VideoFields.svelte';
  import { buildStreams, badStreams, channels, type Camera, type Video } from '#lib/devices/streams';
  import NetworkCameras from '#lib/devices/NetworkCameras.svelte';
  import CameraTest from '#lib/devices/CameraTest.svelte';
  import LocationSelector from '#lib/devices/LocationSelector.svelte';

  const pa = usePending(), cat = useCatalogs();
  const STEPS = [tr('devices.whatShowedUp'), tr('devices.what'), tr('devices.where2'), tr('devices.howMonitored'), tr('devices.review')];
  let step = $state(0), mac = $state(page.url.searchParams.get('mac') ?? ''), error = $state(''), busy = $state(false);
  let f = $state({ name: '', type: '', icon: '', model: '', owner: '', notes: '' });
  let location = $state.raw<E['Location'] | null>(null);
  let mon = $state<E['Monitoring']>({ type: 'ping', port: null, quality: false, offOnPurpose: false });
  let role = $state<E['NetworkRole']>({ syslogSender: false, presence: false, fixedPoint: false, ap: null, rule: null });
  // From «Add device» (a camera entry): ?video=<kind> and ?model=<brand> start it as that camera.
  const asked = page.url.searchParams.get('video') as Video | null, KINDS: Video[] = ['tapo', 'dahua', 'onvif', 'rtsp'];
  if (asked && KINDS.includes(asked)) { f.type = f.icon = 'camera'; f.model = page.url.searchParams.get('model')?.slice(0, 60) ?? ''; }
  let video = $state<Video>(asked && KINDS.includes(asked) ? asked : ''), vText = $state(''), port = $state('');
  let cam = $state<Camera>({ port: '', path: '', profile: '' }), ipCam = $state(''); // ONVIF or RTSP
  const streams = $derived(buildStreams(video, vText, cam)), isIp = $derived(video === 'onvif' || video === 'rtsp');
  const sw = useSwitch(), eq = useDevices();
  /** No link and nobody behind it */
  const free = $derived((sw.data?.ports ?? []).filter((p) => p.state !== 'up' && !p.macs.length));
  const switchDevice = $derived(eq.data?.find((e) => e.type === 'switch'));
  const m = $derived(mac.trim().toLowerCase()), okMac = $derived(!m || /^[0-9a-f]{2}(:[0-9a-f]{2}){5}$/.test(m));
  const seen = $derived(pa.data?.find((x) => x.mac === m));
  const ready = $derived([okMac, !!f.name.trim() && !!f.type && typeof streams !== 'string', true, mon.type !== 'tcp' || !!mon.port, true]);
  let box = $state<HTMLElement>();
  function go(n: number) { step = n; box?.focus(); }
  /** A camera that answered on the network: what it said fills in the form. */
  function useCamera(c: E['DiscoveredCamera']) { mac = c.mac ?? ''; f.name = c.name ?? ''; f.type = f.icon = 'camera'; f.model = c.hardware ?? ''; video = 'onvif'; cam = { port: String(c.port), path: '', profile: '' }; ipCam = c.ip; }
  async function create() {
    busy = true;
    error = '';
    try {
      const e = await request(api.POST('/devices', { body: { name: f.name.trim(), type: f.type, icon: f.icon || f.type, model: f.model, owner: f.owner, notes: f.notes, macs: m ? [m] : [], location, monitoring: mon, networkRole: { ...$state.snapshot(role), fixedPoint: !!location }, ...(video ? { streams: streams as E['Stream'][] } : {}) } }));
      // the device is already saved: if the link fails it's said, but the new device isn't lost
      if (port && switchDevice) await ui.attempt(() => request(api.POST('/network/links', { body: { a: { device: e.id, port: null }, b: { device: switchDevice.id, port }, type: 'cable' } })));
      refresh('inventory');
      ui.notify(tr('devices.nowInventory', { name: e.name }));
      void goto(`/devices/${e.id}`);
    } catch (x) { error = x instanceof Failure ? x.message : tr('devices.somethingWentWrong'); } finally { busy = false; }
  }
</script>

<div class="high">
  <header><a class="link" href="/devices">{tr('devices.devices')}</a><h1><Letters text={tr('devices.addDevice')} /></h1></header>
  {#if !session.can('createDevice')}<p class="empty">{tr('devices.accountCanSeeEverything')}</p>{:else}
    <ol class="steps">{#each STEPS as p, i (p)}<li><button aria-current={step === i ? 'step' : undefined} disabled={i > step && !ready.slice(0, i).every(Boolean)} onclick={() => go(i)}>{p}</button></li>{/each}</ol>
    <div class="body" bind:this={box} tabindex="-1">
      {#key step}<div class="arrives">
        {#if step === 0}
          <h2>{tr('devices.which')}</h2>
          <div class="options">
            {#each pa.data ?? [] as x (x.mac)}<button class="op" aria-pressed={m === x.mac} onclick={() => (mac = x.mac)}><b>{x.vendor || tr('devices.unknownVendor')}</b><span class="mono">{x.mac}</span><span class="dim">{x.where}{ipUtil(x.ip) ? `, ${x.ip}` : ''}, {ago(x.last)}</span>{#if x.privateMac}<span class="warning-t">{tr('devices.privateMacMayChange')}</span>{/if}</button>{:else}<p class="dim">{tr('devices.noNewDevicesNetwork')}</p>{/each}
          </div>
          <NetworkCameras onUse={useCamera} />
          <label class="label mac">{tr('devices.enterMac')} <input class="field mono" bind:value={mac} placeholder="00:00:5e:00:53:…" spellcheck="false" /></label>
          {#if !okMac}<p class="field-error">{tr('devices.sixPairsSeparatedColons')}</p>{/if}
        {:else if step === 1}
          <h2>{tr('devices.whatWhatCalled')}</h2>
          <div class="fields">
            <label class="label">{tr('devices.name')} <input class="field" bind:value={f.name} maxlength="40" required /></label>
            <label class="label">{tr('devices.type')} <select class="field" bind:value={f.type} onchange={() => (f.icon = f.type)}><option value="" disabled>{tr('devices.choose')}</option>{#each cat.data?.types ?? [] as t (t)}<option value={t}>{typeName(t)}</option>{/each}</select></label>
            <label class="label">{tr('devices.model')} <input class="field" bind:value={f.model} maxlength="60" /></label>
            <label class="label">{tr('devices.owner')} <input class="field" bind:value={f.owner} maxlength="40" /></label>
            <VideoFields bind:video bind:text={vText} bind:cam />
            <label class="label width">{tr('devices.notes')} <textarea class="field" rows="3" bind:value={f.notes}></textarea></label>
          </div>
          {#if video === 'dahua' && vText.trim() && typeof streams === 'string'}<p class="field-error" role="alert">{badStreams()}</p>{/if}
          {#if isIp && (cam.path || cam.port) && typeof streams === 'string'}<p class="field-error" role="alert">{streams}</p>{/if}
          {#if video}{@const viewIp = ipUtil(seen?.ip) ?? ''}<CameraTest type={video} channel={channels(vText)?.[0] ?? 1} bind:cam bind:ip={() => ipCam || viewIp, (v) => (ipCam = v)} />{/if}
          <p class="label">{tr('devices.icon')}</p>
          <div class="row icons">{#each cat.data?.icons ?? [] as i (i)}<button class="button icon" aria-label={typeName(i)} aria-pressed={f.icon === i} onclick={() => (f.icon = i)}><Icon n={i} t={22} /></button>{/each}</div>
        {:else if step === 2}
          <h2>{tr('devices.where')}</h2>
          <p class="dim">{tr('devices.tapFloorPlanMoves')}</p>
          <label class="label mac">{tr('devices.switchPort')} <select class="field" bind:value={port}><option value="">{tr('devices.notChosen')}</option>{#each free as p (p.port)}<option value={p.port}>{p.port}{p.description ? `, ${p.description}` : ''}{p.state === 'off' ? tr('devices.shutDown') : ''}</option>{/each}</select><span>{tr('devices.portsFreeRightNow')}</span></label>
          <LocationSelector bind:location name={f.name || tr('devices.device')} />
        {:else if step === 3}
          <h2>{tr('devices.howDoKnowOk')}</h2>
          <div class="options small">
            {#each [['ping', tr('devices.ping'), tr('devices.answersNetwork')], ['tcp', tr('devices.tcpPort'), tr('devices.serviceAnswers')], ['source', tr('devices.ownSource'), tr('devices.collectorReports')], ['none', tr('devices.notMonitored'), tr('devices.onlyListedInventory')]] as [k, t, d] (k)}<button class="op" aria-pressed={mon.type === k} onclick={() => (mon.type = k as typeof mon.type)}><b>{t}</b><span class="dim">{d}</span></button>{/each}
          </div>
          {#if mon.type === 'tcp'}<label class="label mac">{tr('devices.port')} <input class="field" type="number" min="1" max="65535" bind:value={mon.port} /></label>{/if}
          <label class="checkbox"><input type="checkbox" bind:checked={mon.offOnPurpose} /> {tr('devices.switchedOffPurposeNot')}</label>
          <label class="checkbox"><input type="checkbox" bind:checked={mon.quality} /> {tr('devices.alsoMeasureLatencyPacket')}</label>
          <label class="checkbox"><input type="checkbox" bind:checked={role.presence} /> {tr('devices.someoneCarriesTellsWho')}</label>
          <label class="checkbox"><input type="checkbox" bind:checked={role.syslogSender} /> {tr('devices.sendsSyslog')}</label>
          <div class="fields"><RoleFields bind:role /></div>
        {:else}
          <h2>{f.name}</h2>
          <dl class="checks">
            <div><dt>{tr('devices.type')}</dt><dd class="row"><Icon n={f.icon || f.type} /> {typeName(f.type)}</dd></div>
            <div><dt>{tr('devices.mac')}</dt><dd class="mono">{m || tr('devices.noMacYet')}</dd></div>
            {#if seen}<div><dt>{tr('devices.seen2')}</dt><dd>{seen.where}{ipUtil(seen.ip) ? `, ${seen.ip}` : ''}</dd></div>{/if}
            <div><dt>{tr('devices.modelOwner')}</dt><dd>{[f.model, f.owner].filter(Boolean).join(', ') || '—'}</dd></div>
            {#if video}<div><dt>{tr('devices.video')}</dt><dd>{tr('devices.passwordSetLaterPage', { video: video === 'tapo' ? tr('devices.tapoCamera') : video === 'onvif' ? tr('devices.onvifCamera') : video === 'rtsp' ? tr('devices.rtspCamera') : tr('devices.dahuaRecorderChannels', { vText }) })}</dd></div>{/if}
            {#if port}<div><dt>{tr('devices.port')}</dt><dd>{port}</dd></div>{/if}
            {#if role.ap || role.rule}<div><dt>{tr('devices.role')}</dt><dd>{[role.ap && tr('devices.accessPoint3', { ap: role.ap }), role.rule && tr('devices.rule', { rule: role.rule })].filter(Boolean).join(', ')}</dd></div>{/if}
            <div><dt>{tr('devices.location')}</dt><dd>{location ? tr('devices.locationCm', { floor: FLOORS.find((p) => p.id === location?.floor)?.title, x: location.x, y: location.y }) : tr('devices.noFixedLocation2')}</dd></div>
            <div><dt>{tr('devices.monitoring')}</dt><dd>{mon.type === 'none' ? tr('common.none') : mon.type === 'tcp' ? tr('devices.nPort', { port: mon.port }) : mon.type === 'ping' ? tr('devices.ping') : tr('devices.ownSource')}{mon.offOnPurpose ? tr('devices.switchedOffPurpose2') : ''}</dd></div>
          </dl>
          {#if error}<p class="field-error" role="alert">{error}</p>{/if}
        {/if}
      </div>{/key}
    </div>
    <div class="footer">
      <button class="button floorPlan" disabled={step === 0} onclick={() => go(step - 1)}><Icon n="behind" t={18} /> {tr('devices.back')}</button>
      {#if step < 4}<button class="button main" disabled={!ready[step]} onclick={() => go(step + 1)}>{step === 0 && !m ? tr('devices.continueWithoutMac') : tr('devices.continue')}</button>{:else}<button class="button main" disabled={busy} onclick={create}>{busy ? tr('devices.adding') : tr('devices.addDevice')}</button>{/if}
    </div>
  {/if}
</div>

<style>
  .high { max-width: 68rem; margin: 0 auto; padding-top: clamp(1.6rem, 4vh, 3rem); } header { display: grid; gap: 0.5rem; justify-items: start; }
  .steps { display: grid; grid-template-columns: repeat(5, 1fr); gap: 0.5rem; margin: 2rem 0 2.4rem; }
  .steps button { width: 100%; min-height: 3rem; padding: 0; border: 0; border-top: 1px solid var(--edge-strong); background: none; text-align: left; color: var(--t3); cursor: pointer; font-size: 0.88rem; } .steps button:disabled { cursor: default; }
  .steps button[aria-current] { border-top-color: var(--metal); color: var(--light); box-shadow: 0 -1px 0 var(--metal); }
  .body { min-height: 22rem; outline: none; } h2 { font-size: 1.7rem; margin-bottom: 1.3rem; font-weight: 300; }
  .options { display: grid; grid-template-columns: repeat(auto-fill, minmax(17rem, 1fr)); gap: 0.9rem; margin-bottom: 1.6rem; } .small { grid-template-columns: repeat(auto-fill, minmax(13rem, 1fr)); }
  .op { display: grid; gap: 0.25rem; padding: 1.1rem 1.2rem; border: 1px solid var(--edge-strong); border-radius: var(--cut); corner-shape: bevel; background: var(--bg-1); text-align: left; cursor: pointer; font-size: 0.9rem; } .op b { font: 400 1.1rem var(--headings); } .op:hover { border-color: var(--deep); } .op[aria-pressed='true'] { border-color: var(--metal); background: #15130e; }
  .mac { max-width: 24rem; } .fields { display: grid; grid-template-columns: repeat(2, 1fr); gap: 1.1rem 1.6rem; margin-bottom: 1.4rem; } .width { grid-column: 1 / -1; } .icons { gap: 0.4rem; }
  .checks div { display: grid; grid-template-columns: 11rem 1fr; padding: 0.8rem 0; border-bottom: 1px solid var(--edge); } dt { color: var(--t2); } dd { margin: 0; }
  .footer { display: flex; justify-content: space-between; margin-top: 2rem; padding-top: 1.4rem; border-top: 1px solid var(--edge); }
  @media (max-width: 620px) { .steps { grid-template-columns: repeat(5, 1fr); } .steps button { font-size: 0; min-height: 1.5rem; } .steps button[aria-current] { font-size: 0.85rem; white-space: nowrap; } .fields { grid-template-columns: minmax(0, 1fr); } .checks div { grid-template-columns: 7rem 1fr; } }
</style>

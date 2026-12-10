<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import Series from '#lib/operations/Series.svelte';
  let { device }: { device: string } = $props();
</script>

<Series l={[{ key: `pc.${device}.cpu`, name: tr('devices.cpu') }, { key: `pc.${device}.ram`, name: tr('devices.memory') }]} range={[0, 100]} height={8} />

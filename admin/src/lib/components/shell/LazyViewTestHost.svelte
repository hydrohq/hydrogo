<script lang="ts">
  import LazyView from './LazyView.svelte';
  import LazyViewTestChild from './LazyViewTestChild.svelte';

  let { collectionType }: { collectionType: string } = $props();
  const load = async () => ({ default: LazyViewTestChild });
</script>

<LazyView {load} props={{ type: collectionType }} />

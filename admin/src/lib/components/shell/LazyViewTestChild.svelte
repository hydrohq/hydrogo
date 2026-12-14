<script lang="ts">
  let { type }: { type: string } = $props();
</script>

<div data-testid="lazy-child">collection:{type}</div>

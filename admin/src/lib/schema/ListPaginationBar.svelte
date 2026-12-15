<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';

  interface Props {
    shown: number;
    page: number;
    pageSize: number;
    hasMore: boolean;
    onPrev: () => void;
    onNext: () => void;
  }

  let { shown, page, pageSize, hasMore, onPrev, onNext }: Props = $props();
</script>

<div class="flex items-center justify-between px-4 py-2.5 lg:px-5 border-t border-border bg-background text-xs text-muted-foreground">
  <span class="tabular-nums">
    {shown === 0
      ? t('schema.showing', { shown: 0, total: 0 })
      : t('schema.showingRange', {
          from: (page - 1) * pageSize + 1,
          to: (page - 1) * pageSize + shown,
        })}
  </span>
  <div class="flex items-center gap-2">
    <button
      type="button"
      disabled={page <= 1}
      onclick={onPrev}
      class="h-7 px-2.5 rounded-md border border-input bg-background text-xs font-medium disabled:opacity-50 disabled:cursor-not-allowed hover:bg-accent transition-colors cursor-pointer"
    >{t('common.previous')}</button>
    <button
      type="button"
      disabled={!hasMore}
      onclick={onNext}
      class="h-7 px-2.5 rounded-md border border-input bg-background text-xs font-medium disabled:opacity-50 disabled:cursor-not-allowed hover:bg-accent transition-colors cursor-pointer"
    >{t('common.next')}</button>
  </div>
</div>

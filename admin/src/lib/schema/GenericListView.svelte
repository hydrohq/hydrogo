<script lang="ts">
  import { untrack } from 'svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { api, formatApiClientError } from '$lib/api/client';
  import ContentImportModal from './ContentImportModal.svelte';
  import CollectionTrashModal from './CollectionTrashModal.svelte';
  import FavoritePinButton from './FavoritePinButton.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { auth } from '$lib/stores/auth.svelte';
  import { router } from '$lib/router.svelte';
  import type { ContentItem, ApiResponse, Field } from '$lib/api/types';
  import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
  import GenericItemModal from './GenericItemModal.svelte';
  import SelectOptionsModal from './SelectOptionsModal.svelte';
  import ViewTabsBar from './ViewTabsBar.svelte';
  import KanbanBoardView from './KanbanBoardView.svelte';
  import CalendarGridView from './CalendarGridView.svelte';
  import CollectionKpiStrip from './CollectionKpiStrip.svelte';
  import ListPaginationBar from './ListPaginationBar.svelte';
  import ListTableView from './ListTableView.svelte';
  import FilterMenuButton from './FilterMenuButton.svelte';
  import CompoundFilterBuilder from './CompoundFilterBuilder.svelte';
  import ColumnPickerMenu from './ColumnPickerMenu.svelte';
  import SavedViewsBar from './SavedViewsBar.svelte';
  import ListOverflowMenu from './ListOverflowMenu.svelte';
  import ListBulkToolbar from './ListBulkToolbar.svelte';
  import RecordPreviewDrawer from './RecordPreviewDrawer.svelte';
  import { buildAggregateFilterParams, type CalcMetric } from './aggregateQuery';
  import {
    buildSharedFilterParams,
    canShareCollectionViews,
    fieldKeyOf,
    legacyFilterOptions,
    readableFilterableFields,
    readableListableFields,
    resolveListColumns,
    type FilterRule,
    type SavedView,
  } from './filterRules';
  import { applyTabFilter } from './views';
  import { expandParam, recordTitle, relationTarget, relationValueField } from './relations';
  import { setRecordList } from './recordNav';
  import { hiddenStatusField, setPublication, usesDrafts } from './publication';
  import { confirmAction } from '$lib/confirm';
  import { collectionLabel } from '$lib/i18n/labels';
  import { formatApiMutationError, patchInlineCell } from './listMutations';

  interface Props {
    type: string;
    initialItemId?: string | null;
  }

  let { type, initialItemId = null }: Props = $props();

  const collection = $derived(schema.getCollection(type));
  let items = $state<ContentItem[]>([]);
  let loading = $state(true);
  let search = $state('');
  let settledSearch = $state('');
  let page = $state(1);
  let hasMore = $state(false);
  const PAGE_SIZE = 25;
  let statusFilter = $state('');
  let fieldFilters = $state<Record<string, string>>({});
  let filterRules = $state<FilterRule[]>([]);
  let visibleColumnKeys = $state<string[] | null>(null);
  let activeSavedViewId = $state<string | null>(null);
  let calcMetrics = $state<Record<string, CalcMetric>>({});
  let sortField = $state('');
  let activeTabId = $state<string | null>(null);
  let viewMode = $state<'list' | 'kanban' | 'calendar'>('list');
  let tabCountsRefresh = $state(0);
  const activeTab = $derived(
    (collection?.views?.tabs ?? []).find((tb) => tb.id === activeTabId) ?? null
  );
  let slugLookup = $state<Record<string, Record<string, string>>>({});
  let optionsModalOpen = $state(false);
  let previewItem = $state<ContentItem | null>(null);

  // Modal state is retained only when initialItemId is explicitly passed by an embedder.
  let modalOpen = $state(false);
  let activeItemId = $state<string | null>(null);

  let deleteTargetId = $state<string | null>(null);
  let deleteLoading = $state(false);

  const listFields = $derived.by(() => {
    if (!collection?.fields) return [];
    const hidden = hiddenStatusField(collection);
    const fields = collection.fields.filter((f) => fieldKeyOf(f) !== hidden);
    const explicit = fields.filter((f) => f.visible_in_list || f.list);
    return explicit.length > 0 ? explicit : fields.slice(0, 4);
  });

  const canReadPerm = (p?: string) => !p || auth.hasPermission(p);
  const canShareViews = $derived(canShareCollectionViews(collection, (p) => auth.hasPermission(p)));
  const allListableFields = $derived(
    readableListableFields(collection, canReadPerm, hiddenStatusField(collection))
  );
  const activeListFields = $derived(
    resolveListColumns(allListableFields, visibleColumnKeys, listFields)
  );
  const compoundFilterFields = $derived(
    readableFilterableFields(collection, canReadPerm, hiddenStatusField(collection))
  );
  const hasStatus = $derived(Boolean(collection?.workflow?.enabled || usesDrafts(collection)));
  const currentSavedViewConfig = $derived({
    filters: filterRules,
    sort: sortField || undefined,
    columns: visibleColumnKeys ?? undefined,
    status: hasStatus && statusFilter ? statusFilter : undefined,
  });
  function applySavedView(view: SavedView | null) {
    activeSavedViewId = view ? view.id : null;
    fieldFilters = {};
    filterRules = (view?.config?.filters ?? []).map((r) => ({ field: r.field, op: r.op, value: r.value }));
    sortField = view?.config?.sort ?? '';
    visibleColumnKeys = view?.config?.columns?.length ? [...view.config.columns] : null;
    if (hasStatus) statusFilter = view?.config?.status ?? '';
    page = 1;
    // Columns may be the only difference from the current view (and relation
    // columns need their expanded labels), so always refresh the list.
    void loadItems();
  }

  const filterableFields = $derived(
    (collection?.fields ?? []).filter((f) => f.filterable && fieldKeyOf(f) !== hiddenStatusField(collection) && (f.kind === 'select' || f.kind === 'boolean'))
  );
  const manageSelectField = $derived.by(() => {
    if (collection?.source !== 'content_type' || !auth.hasPermission('admin.content.write')) return null;
    const selects = (collection.fields ?? []).filter((f) => f.kind === 'select' && fieldKeyOf(f) !== hiddenStatusField(collection));
    return selects.find((f) => fieldKeyOf(f) === 'category') ?? selects[0] ?? null;
  });
  const hasServerSearch = $derived(collection?.source !== 'content_type' || (collection?.fields ?? []).some((f) => f.searchable));
  const filteredItems = $derived.by(() => {
    const q = search.trim().toLowerCase();
    return !q || hasServerSearch ? items : items.filter((item) => JSON.stringify(item).toLowerCase().includes(q));
  });

  const bulkEnabled = $derived(
    Boolean(collection?.api_path?.startsWith('/api/v1/admin/content/'))
  );
  let selected = $state<Record<string, boolean>>({});
  const selectedIds = $derived(Object.keys(selected).filter((id) => selected[id]));
  let bulkDeleteOpen = $state(false);
  let bulkLoading = $state(false);
  let bulkError = $state('');

  const allShownSelected = $derived(
    filteredItems.length > 0 && filteredItems.every((item) => selected[item.id])
  );

  function toggleAll() {
    const next = !allShownSelected;
    const map: Record<string, boolean> = { ...selected };
    for (const item of filteredItems) map[item.id] = next;
    selected = map;
  }

  async function confirmBulkDelete() {
    if (!collection) return;
    bulkLoading = true; bulkError = '';
    try {
      await api.post('/api/v1/admin/content/_batch', { operations: selectedIds.map((id) => ({ op: 'delete', type, id })) });
      bulkDeleteOpen = false; selected = {}; tabCountsRefresh++; await loadItems();
    } catch (err) {
      bulkError = formatApiMutationError(err, t('schema.requestId'), t('schema.bulkFailed'));
      bulkDeleteOpen = false;
    } finally { bulkLoading = false; }
  }

  const csvBase = $derived(collection?.api_path || `/api/v1/admin/content/${type}`);
  let importModalOpen = $state(false);
  let trashModalOpen = $state(false);
  let importMessage = $state('');
  let importFailed = $state(false);

  async function handleImported(count: number) {
    importModalOpen = false;
    importFailed = false;
    importMessage = t('schema.importDone', { count });
    tabCountsRefresh++;
    await loadItems();
  }

  let loadedKey = '';
  const visibleColumnSignature = $derived(
    visibleColumnKeys !== null
      ? visibleColumnKeys.join(',')
      : activeListFields.map((f) => fieldKeyOf(f)).join(',')
  );
  const queryKey = () =>
    `${type}|${statusFilter}|${hasServerSearch ? search.trim() : ''}|${sortField}|${activeTabId ?? ''}|${viewMode}|${visibleColumnSignature}|${JSON.stringify(fieldFilters)}|${JSON.stringify(filterRules)}`;

  const aggregateFilterParams = $derived(
    buildAggregateFilterParams({
      search: settledSearch,
      hasServerSearch,
      statusFilter,
      hasStatus,
      fieldFilters,
      filterRules,
      tabFilter: activeTab ? activeTab.resolved_filter || activeTab.filter : null,
    })
  );
  let actingId = $state<string | null>(null);

  async function togglePublication(item: ContentItem, e: MouseEvent) {
    e.stopPropagation();
    if (!collection) return;
    const target = (item.status || 'draft') === 'published' ? 'draft' : 'published';
    const publishing = target === 'published';
    if (
      !(await confirmAction({
        title: t(publishing ? 'schema.confirm.publishTitle' : 'schema.confirm.unpublishTitle'),
        description: t(publishing ? 'schema.confirm.publishDesc' : 'schema.confirm.unpublishDesc'),
        confirmLabel: t(publishing ? 'schema.confirm.publishButton' : 'schema.confirm.unpublishButton'),
        cancelLabel: t('common.cancel'),
        variant: publishing ? 'primary' : 'destructive',
      }))
    ) {
      return;
    }
    actingId = String(item.id);
    try {
      await setPublication(
        collection.api_path || `/api/v1/admin/content/${type}`,
        String(item.id),
        target,
        { status: item.status, version: Number(item.version) || 0 }
      );
      tabCountsRefresh++;
      await loadItems();
    } catch (err) {
      bulkError = formatApiClientError(err, t('schema.err.saveItem'));
    } finally {
      actingId = null;
    }
  }

  async function loadSlugLookups(fields: Field[]) {
    for (const f of fields) {
      if (f.widget !== 'relation') continue;
      const target = relationTarget(f);
      if (!target || slugLookup[target]) continue;
      const targetCol = schema.getCollection(target);
      const targetEndpoint = targetCol?.api_path || `/api/v1/admin/content/${target}`;
      const valField = relationValueField(f);
      try {
        const res = await api.get<ApiResponse<Record<string, unknown>[]>>(targetEndpoint, {
          params: { limit: 100 },
        });
        const nextMap: Record<string, string> = {};
        for (const rec of res?.data ?? []) {
          const title = recordTitle(rec, targetCol?.title_field);
          const key = rec[valField] !== undefined ? String(rec[valField]) : String(rec.id ?? '');
          if (key) nextMap[key] = title;
          if (rec.id) nextMap[String(rec.id)] = title;
        }
        slugLookup = { ...slugLookup, [target]: nextMap };
      } catch {
        slugLookup = { ...slugLookup, [target]: {} };
      }
    }
  }

  async function loadItems() {
    if (!collection) return;
    loading = true;
    loadedKey = queryKey();
    settledSearch = hasServerSearch ? search.trim() : '';
    void loadSlugLookups(activeListFields);
    try {
      const pageLimit = viewMode === 'kanban' ? 100 : PAGE_SIZE;
      const params: Record<string, string | number> = {
        limit: pageLimit,
        offset: viewMode === 'kanban' ? 0 : (page - 1) * PAGE_SIZE,
        ...buildSharedFilterParams({
          search,
          hasServerSearch,
          statusFilter,
          hasStatus,
          fieldFilters,
          filterRules,
        }),
      };
      if (sortField) params.sort = sortField;
      applyTabFilter(params, activeTab ? (activeTab.resolved_filter || activeTab.filter) : null);
      const expand = expandParam(activeListFields);
      if (expand) params.expand = expand;
      const res = await api.get<ApiResponse<ContentItem[]>>(
        collection.api_path || `/api/v1/admin/content/${type}`,
        { params }
      );
      if (res && res.data) {
        items = Array.isArray(res.data) ? res.data : [];
        hasMore = Boolean((res.metadata as { has_more?: boolean } | undefined)?.has_more);
        setRecordList(type, items.map((item) => String(item.id)));
      }
    } catch (e) {
      bulkError = formatApiClientError(e, t('api.error.requestFailed'));
      items = [];
    } finally {
      loading = false;
    }
  }

  function canSortField(f: Field): boolean {
    return (
      collection?.source === 'content_type' &&
      !f.private &&
      f.kind !== 'relation' &&
      f.kind !== 'media' &&
      f.widget !== 'media'
    );
  }

  function toggleSort(key: string) {
    if (!key) return;
    if (sortField === key) sortField = `-${key}`;
    else if (sortField === `-${key}`) sortField = '';
    else sortField = key;
  }

  function openCreate() {
    if (initialItemId) {
      activeItemId = 'new';
      modalOpen = true;
      return;
    }
    router.navigate(`/content/${type}/new`);
  }

  function openEdit(id: string, e?: MouseEvent) {
    if (e) e.stopPropagation();
    if (initialItemId) {
      activeItemId = id;
      modalOpen = true;
      return;
    }
    router.navigate(`/content/${type}/${id}`);
  }

  function closeModal() {
    modalOpen = false;
    activeItemId = null;
    if (router.path !== `/content/${type}`) {
      router.navigate(`/content/${type}`);
    }
  }

  async function handleInlinePatch(item: ContentItem, fieldKey: string, nextValue: unknown): Promise<boolean> {
    if (!collection) return false;
    bulkError = '';
    const result = await patchInlineCell(csvBase, item, fieldKey, nextValue, (err) =>
      formatApiMutationError(err, t('schema.requestId'), t('schema.inline.saveFailed'))
    );
    if (result.error) { bulkError = result.error; return false; }
    if (result.data) {
      items = items.map((row) => (String(row.id) === String(item.id) ? result.data! : row));
      tabCountsRefresh++;
    }
    return true;
  }

  function handleDelete(id: string, e: MouseEvent) {
    e.stopPropagation();
    deleteTargetId = id;
  }

  async function confirmDelete() {
    if (!deleteTargetId) return;
    deleteLoading = true;
    try {
      await api.delete(
        `${collection?.api_path || `/api/v1/admin/content/${type}`}/${deleteTargetId}`
      );
      deleteTargetId = null;
      tabCountsRefresh++;
      await loadItems();
    } catch (err: any) {
      bulkError = formatApiClientError(err, t('common.delete'));
    } finally {
      deleteLoading = false;
    }
  }

  $effect(() => {
    if (type) {
      untrack(() => {
        page = 1;
        statusFilter = '';
        fieldFilters = {};
        filterRules = [];
        visibleColumnKeys = null;
        activeSavedViewId = null;
        sortField = '';
        search = '';
        settledSearch = '';
        calcMetrics = {};
        previewItem = null;
        activeTabId = null;
        viewMode = 'list';
        selected = {};
        slugLookup = {};
        bulkError = '';
        void loadItems();
      });
    }
  });

  $effect(() => {
    const key = queryKey();
    if (key === loadedKey) return;
    const delay = hasServerSearch && search.trim() ? 300 : 0;
    const timer = setTimeout(() => {
      page = 1;
      void loadItems();
    }, delay);
    return () => clearTimeout(timer);
  });

  $effect(() => {
    if (initialItemId) {
      activeItemId = initialItemId;
      modalOpen = true;
    }
  });
</script>

{#if initialItemId}
  <GenericItemModal
    open={modalOpen}
    {type}
    itemId={activeItemId}
    onclose={closeModal}
    onsaved={loadItems}
  />
{/if}

{#if manageSelectField}
  <SelectOptionsModal
    open={optionsModalOpen}
    collectionId={type}
    fieldId={fieldKeyOf(manageSelectField)}
    fieldLabel={manageSelectField.label || fieldKeyOf(manageSelectField)}
    onclose={() => { optionsModalOpen = false; }}
    onupdated={() => { void loadItems(); }}
  />
{/if}

<ConfirmDialog
  open={deleteTargetId !== null}
  title={t('schema.deleteTitle', { name: collection?.singular || collection?.label || t('schema.item') })}
  description={t('schema.deleteDescription')}
  loading={deleteLoading}
  onconfirm={confirmDelete}
  oncancel={() => { deleteTargetId = null; }}
/>

<ConfirmDialog
  open={bulkDeleteOpen}
  title={t('schema.bulkDeleteTitle', { count: selectedIds.length })}
  description={t('schema.bulkDeleteDescription')}
  loading={bulkLoading}
  onconfirm={confirmBulkDelete}
  oncancel={() => { bulkDeleteOpen = false; }}
/>

{#if schema.isLoading}
  <div class="p-12 text-center text-xs text-muted-foreground flex flex-col items-center justify-center gap-2">
    <div class="size-6 animate-spin rounded-full border-2 border-primary border-t-transparent"></div>
    <span>{t('schema.loadingSchema', { type })}</span>
  </div>
{:else if !collection}
  <div class="p-12 text-center text-xs text-muted-foreground">
    <p>{t('schema.notFoundBefore')} <strong>{type}</strong> {t('schema.notFoundAfter')}</p>
    <button
      type="button"
      class="mt-4 inline-flex items-center gap-1.5 h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground transition-colors cursor-pointer"
      onclick={() => router.navigate('/dashboard')}
    >{t('schema.backToDashboard')}</button>
  </div>
{:else}
  <div class="-mx-4 -my-4 lg:-mx-6 lg:-my-6 flex flex-1 flex-col bg-background">
    <!-- Band 1: Unified Full-Bleed Views, Saved Presets & Controls Bar -->
    <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-b border-border bg-background px-4 py-2 lg:px-6 min-h-11">
      <div class="flex min-w-0 basis-full flex-nowrap items-center gap-1.5 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden sm:basis-auto sm:flex-1">
        {#if hasStatus}
          <div class="inline-flex h-7 items-center rounded-md bg-muted/60 p-0.5 text-muted-foreground">
            <button
              type="button"
              class="inline-flex items-center justify-center whitespace-nowrap rounded px-2.5 h-6 text-xs transition-colors cursor-pointer {statusFilter === '' ? 'bg-background text-foreground font-medium shadow-2xs' : 'hover:text-foreground'}"
              onclick={() => { statusFilter = ''; }}
            >{t('common.all')}</button>
            <button
              type="button"
              class="inline-flex items-center justify-center whitespace-nowrap rounded px-2.5 h-6 text-xs transition-colors cursor-pointer {statusFilter === 'published' ? 'bg-background text-foreground font-medium shadow-2xs' : 'hover:text-foreground'}"
              onclick={() => { statusFilter = 'published'; }}
            >{t('common.published')}</button>
            <button
              type="button"
              class="inline-flex items-center justify-center whitespace-nowrap rounded px-2.5 h-6 text-xs transition-colors cursor-pointer {statusFilter === 'draft' ? 'bg-background text-foreground font-medium shadow-2xs' : 'hover:text-foreground'}"
              onclick={() => { statusFilter = 'draft'; }}
            >{t('news.list.drafts')}</button>
          </div>
        {/if}
        {#if collection.views?.tabs?.length}
          <ViewTabsBar
            endpoint={csvBase}
            tabs={collection.views.tabs}
            {activeTabId}
            refreshKey={tabCountsRefresh}
            onSelect={(tab) => {
              activeTabId = tab?.id ?? null;
              page = 1;
            }}
          />
        {/if}

        {#if bulkEnabled && viewMode === 'list'}
          <SavedViewsBar
            endpoint={csvBase}
            collectionId={type}
            activeViewId={activeSavedViewId}
            currentConfig={currentSavedViewConfig}
            canShare={canShareViews}
            onSelect={applySavedView}
          />
        {/if}

        {#if collection.source !== 'content_type'}
          {#each filterableFields as ff (fieldKeyOf(ff))}
            {@const fk = fieldKeyOf(ff)}
            <FilterMenuButton
              label={ff.label || fk}
              value={fieldFilters[fk] ?? ''}
              options={legacyFilterOptions(ff)}
              onchange={(val) => {
                const next = { ...fieldFilters };
                if (val === '') delete next[fk];
                else next[fk] = val;
                fieldFilters = next;
              }}
            />
          {/each}
        {/if}
      </div>

      <!-- Right Controls: On mobile Row 1 = Search + Add CTA, Row 2 = Utility tools; on sm+ single inline row -->
      <div class="flex w-full sm:w-auto flex-wrap items-center justify-start sm:justify-end gap-1.5 sm:flex-nowrap min-w-0">
        <div class="relative order-1 flex-1 min-w-0 sm:flex-none sm:w-44 lg:w-52">
          <svg class="absolute left-2.5 top-1.5 size-3.5 text-muted-foreground pointer-events-none" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <circle cx="11" cy="11" r="8"></circle>
            <line x1="21" y1="21" x2="16.65" y2="16.65"></line>
          </svg>
          <input
            type="search"
            placeholder={t('schema.search', { name: collectionLabel(collection.id, collection.plural || collection.label || type, collection.labels).toLowerCase() })}
            bind:value={search}
            class="h-7 w-full rounded-md border border-input bg-muted/35 pl-7 pr-2.5 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring focus:bg-background transition-colors"
          />
        </div>

        <button
          type="button"
          class="order-2 sm:order-last inline-flex items-center gap-1 h-7 px-2.5 rounded-md bg-primary text-primary-foreground hover:bg-primary/90 text-xs font-medium shadow-xs cursor-pointer shrink-0 transition-colors"
          onclick={openCreate}
        >
          <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <line x1="12" y1="5" x2="12" y2="19"></line>
            <line x1="5" y1="12" x2="19" y2="12"></line>
          </svg>
          <span>{t('schema.add', { name: collection.singular || collection.label || t('schema.item') })}</span>
        </button>

        <div class="hidden h-4 w-px shrink-0 bg-border sm:block sm:order-2"></div>
        <div class="order-3 sm:order-3 flex w-full sm:w-auto flex-wrap items-center justify-start gap-1.5">
          {#if collection.source === 'content_type'}
            <CompoundFilterBuilder
              fields={compoundFilterFields}
              rules={filterRules}
              mode="trigger"
              align="right"
              onchange={(nextRules) => { filterRules = nextRules; }}
            />
          {/if}
          {#if viewMode === 'list' && allListableFields.length > 1}
            <ColumnPickerMenu
              allFields={allListableFields}
              visibleKeys={activeListFields.map(fieldKeyOf)}
              hasCustomColumns={visibleColumnKeys !== null}
              onchange={(nextKeys) => {
                visibleColumnKeys = nextKeys;
                page = 1;
                void loadItems();
              }}
            />
          {/if}

          <FavoritePinButton kind="collection" collectionId={collection.id} label={collectionLabel(collection.id, collection.plural || collection.label || type, collection.labels)} path={`/content/${type}`} compact />
          <ListOverflowMenu
            manageLabel={manageSelectField ? (fieldKeyOf(manageSelectField) === 'category' ? t('schema.manageCategories') : t('schema.manageOptions')) : null}
            exportHref={bulkEnabled ? `${csvBase}/_export` : null}
            canImport={Boolean(bulkEnabled && auth.hasPermission('admin.content.write'))}
            trashLabel={bulkEnabled && auth.hasPermission('admin.content.write') ? t('schema.trash.button') : null}
            onManage={() => { optionsModalOpen = true; }}
            onImport={() => { importModalOpen = true; }}
            onOpenTrash={() => { trashModalOpen = true; }}
          />

          {#if collection.views?.kanban || collection.views?.calendar}
            <div class="inline-flex h-7 items-center rounded-md border border-input bg-muted/60 p-0.5 text-muted-foreground">
              <button
                type="button"
                onclick={() => { viewMode = 'list'; }}
                class="h-6 px-2 rounded text-xs font-medium cursor-pointer transition-colors {viewMode === 'list' ? 'bg-background text-foreground shadow-2xs' : 'hover:text-foreground'}"
              >{t('schema.views.listMode')}</button>
              {#if collection.views?.kanban}
                <button
                  type="button"
                  onclick={() => { viewMode = 'kanban'; }}
                  class="h-6 px-2 rounded text-xs font-medium cursor-pointer transition-colors {viewMode === 'kanban' ? 'bg-background text-foreground shadow-2xs' : 'hover:text-foreground'}"
                >{collection.views.kanban.label || t('schema.views.kanbanMode')}</button>
              {/if}
              {#if collection.views?.calendar}
                <button
                  type="button"
                  onclick={() => { viewMode = 'calendar'; }}
                  class="h-6 px-2 rounded text-xs font-medium cursor-pointer transition-colors {viewMode === 'calendar' ? 'bg-background text-foreground shadow-2xs' : 'hover:text-foreground'}"
                >{collection.views.calendar.label || t('schema.views.calendarMode')}</button>
              {/if}
            </div>
          {/if}
        </div>
      </div>
    </div>

    <!-- Band 1b: Dedicated Active Compound Filter Chips Strip -->
    {#if collection.source === 'content_type' && filterRules.length > 0}
      <div class="border-b border-border bg-muted/20 px-4 py-1.5 lg:px-5">
        <CompoundFilterBuilder
          fields={compoundFilterFields}
          rules={filterRules}
          mode="chips"
          onchange={(nextRules) => { filterRules = nextRules; }}
        />
      </div>
    {/if}

    {#if bulkEnabled && selectedIds.length > 0}
      <ListBulkToolbar {selectedIds} {items} fields={collection.fields} endpoint={collection.api_path || `/api/v1/admin/content/${type}`} collectionType={type} bulkActions={collection.bulk_actions ?? []} onclear={() => { selected = {}; }} ondelete={() => { bulkDeleteOpen = true; }} onmutated={() => { selected = {}; tabCountsRefresh++; void loadItems(); }} />
    {/if}
    {#if importMessage}
      <p class="border-b border-border px-4 py-1.5 text-xs lg:px-5 {importFailed ? 'text-destructive' : 'text-muted-foreground'}" role={importFailed ? 'alert' : 'status'}>{importMessage}</p>
    {/if}
    {#if bulkError}
      <p class="border-b border-border px-4 py-1.5 text-xs text-destructive lg:px-5" role="alert">{bulkError}</p>
    {/if}

    <!-- Band 2: Flush Edge-to-Edge KPI Strip -->
    {#if viewMode === 'list' && collection.source === 'content_type'}
      <CollectionKpiStrip
        {collection}
        listFields={activeListFields}
        endpoint={csvBase}
        filterParams={aggregateFilterParams}
        refreshKey={tabCountsRefresh}
      />
    {/if}

    <!-- Band 3: Flush Edge-to-Edge Data Grid -->
    <div class="flex flex-1 flex-col bg-background overflow-hidden">
      {#if viewMode === 'calendar' && collection.views?.calendar}
        <div class="p-4">
          <CalendarGridView
            {collection}
            endpoint={csvBase}
            tabFilter={activeTab ? (activeTab.resolved_filter || activeTab.filter) : null}
            {fieldFilters}
            onOpenRecord={(id) => openEdit(id)}
            onChanged={() => {
              tabCountsRefresh++;
              void loadItems();
            }}
          />
        </div>
      {:else if loading}
        <div class="p-12 text-center text-xs text-muted-foreground">
          {t('schema.loadingItems', { name: (collection.plural || collection.label || type).toLowerCase() })}
        </div>
      {:else if viewMode === 'kanban' && collection.views?.kanban}
        <div class="p-4">
          <KanbanBoardView
            {collection}
            endpoint={csvBase}
            items={filteredItems}
            onOpenRecord={(id) => openEdit(id)}
            onMoved={() => {
              tabCountsRefresh++;
              void loadItems();
            }}
          />
        </div>
      {:else if filteredItems.length === 0}
        <div class="p-12 text-center text-xs text-muted-foreground flex flex-col items-center justify-center gap-3">
          <p>{t('schema.empty')}</p>
          <button
            type="button"
            class="inline-flex items-center gap-1.5 h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground transition-colors cursor-pointer"
            onclick={openCreate}
          >{t('schema.createFirst', { name: collection.singular || collection.label || t('schema.item') })}</button>
        </div>
      {:else}
        <ListTableView
          {collection}
          fields={activeListFields}
          items={filteredItems}
          {bulkEnabled}
          {hasStatus}
          {sortField}
          {allShownSelected}
          bind:selected
          {slugLookup}
          {actingId}
          endpoint={csvBase}
          {aggregateFilterParams}
          refreshKey={tabCountsRefresh}
          bind:calcMetrics
          {canSortField}
          onToggleSort={toggleSort}
          onToggleAll={toggleAll}
          onPreview={(item) => { previewItem = item; }}
          onTogglePublication={togglePublication}
          onEdit={openEdit}
          onDelete={handleDelete}
          onInlinePatch={bulkEnabled ? handleInlinePatch : undefined}
        />

        <ListPaginationBar
          shown={filteredItems.length}
          {page}
          pageSize={PAGE_SIZE}
          {hasMore}
          onPrev={() => {
            page--;
            loadItems();
          }}
          onNext={() => {
            page++;
            loadItems();
          }}
        />
      {/if}
    </div>
  </div>

  {#if bulkEnabled}
    <ContentImportModal bind:open={importModalOpen} base={csvBase} label={collection?.plural || collection?.label || type} onclose={() => { importModalOpen = false; }} onimported={handleImported} />
    <CollectionTrashModal open={trashModalOpen} collectionId={type} label={collection?.plural || collection?.label || type} onclose={() => { trashModalOpen = false; }} onrestored={() => { tabCountsRefresh++; void loadItems(); }} />
  {/if}

  <RecordPreviewDrawer
    open={previewItem !== null}
    {collection}
    item={previewItem}
    {slugLookup}
    onclose={() => { previewItem = null; }}
    onOpenFull={(id) => {
      previewItem = null;
      openEdit(id);
    }}
    onDelete={auth.hasPermission('admin.content.write') ? (id) => {
      previewItem = null;
      deleteTargetId = id;
    } : undefined}
  />
{/if}

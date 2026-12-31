import { api } from '$lib/api/client';
import type {
  AdminAppShell,
  AdminAppSidebarGroup,
  AdminSchema,
  Collection,
  ApiResponse,
  ConfirmPrompt,
  Field,
} from '$lib/api/types';
import { i18n } from '$lib/i18n/index.svelte';

function localizeConfirm(prompt: ConfirmPrompt | undefined, locale: string): ConfirmPrompt | undefined {
  if (!prompt) return prompt;
  const title = prompt.titles?.[locale];
  const message = prompt.messages?.[locale];
  const button = prompt.buttons?.[locale];
  if (!title && !message && !button) return prompt;
  return {
    ...prompt,
    ...(title ? { title } : {}),
    ...(message ? { message } : {}),
    ...(button ? { button } : {}),
  };
}

function localizeField(field: Field, locale: string): Field {
  const nextLabel = field.labels?.[locale];
  const nextHelp = field.helps?.[locale];
  const nextPlaceholder = field.placeholders?.[locale];
  const hasOptionLabels = Boolean(
    field.options?.length &&
      field.option_labels &&
      field.options.some((opt) => {
        const val = typeof opt === 'string' ? opt : String(opt.value);
        return Boolean(field.option_labels?.[val]?.[locale]);
      }),
  );
  let childFieldsChanged = false;
  const nextChildFields = field.fields?.map((child) => {
    const localizedChild = localizeField(child, locale);
    if (localizedChild !== child) childFieldsChanged = true;
    return localizedChild;
  });
  if (!nextLabel && !nextHelp && !nextPlaceholder && !hasOptionLabels && !childFieldsChanged) return field;
  const nextOptions = hasOptionLabels
    ? field.options!.map((opt) => {
        const val = typeof opt === 'string' ? opt : String(opt.value);
        const translated = field.option_labels?.[val]?.[locale];
        if (!translated) return opt;
        return { value: val, label: translated };
      })
    : field.options;
  return {
    ...field,
    label: nextLabel || field.label,
    ...(nextHelp ? { help: nextHelp } : {}),
    ...(nextPlaceholder ? { placeholder: nextPlaceholder } : {}),
    ...(hasOptionLabels ? { options: nextOptions } : {}),
    ...(childFieldsChanged ? { fields: nextChildFields } : {}),
  };
}

/** Swaps in the content type's own translations (label, description, options, views) for the active admin language. */
export function localizeCollection(collection: Collection, locale: string): Collection {
  let fieldsChanged = false;
  const nextFields = collection.fields?.map((field) => {
    const localized = localizeField(field, locale);
    if (localized !== field) fieldsChanged = true;
    return localized;
  });
  const nextLabel = collection.labels?.[locale];
  const nextDescription = collection.descriptions?.[locale];

  let viewsChanged = false;
  let nextViews = collection.views;
  if (collection.views) {
    const nextTabs = collection.views.tabs?.map((tab) => {
      const tl = tab.labels?.[locale];
      if (!tl) return tab;
      viewsChanged = true;
      return { ...tab, label: tl };
    });
    const kanbanLabel = collection.views.kanban?.labels?.[locale];
    const nextKanban = kanbanLabel && collection.views.kanban
      ? ((viewsChanged = true), { ...collection.views.kanban, label: kanbanLabel })
      : collection.views.kanban;
    const calLabel = collection.views.calendar?.labels?.[locale];
    const nextCalendar = calLabel && collection.views.calendar
      ? ((viewsChanged = true), { ...collection.views.calendar, label: calLabel })
      : collection.views.calendar;
    if (viewsChanged) {
      nextViews = {
        ...collection.views,
        ...(nextTabs ? { tabs: nextTabs } : {}),
        ...(nextKanban ? { kanban: nextKanban } : {}),
        ...(nextCalendar ? { calendar: nextCalendar } : {}),
      };
    }
  }

  let actionsChanged = false;
  const nextActions = collection.actions?.map((act) => {
    const label = act.labels?.[locale];
    const confirm = localizeConfirm(act.confirm, locale);
    if (!label && confirm === act.confirm) return act;
    actionsChanged = true;
    return { ...act, label: label || act.label, confirm };
  });

  let bulkActionsChanged = false;
  const nextBulkActions = collection.bulk_actions?.map((act) => {
    const label = act.labels?.[locale];
    const confirm = localizeConfirm(act.confirm, locale);
    if (!label && confirm === act.confirm) return act;
    bulkActionsChanged = true;
    return { ...act, label: label || act.label, confirm };
  });

  let conversionsChanged = false;
  const nextConversions = collection.conversions?.map((conv) => {
    const label = conv.labels?.[locale];
    const confirm = localizeConfirm(conv.confirm, locale);
    if (!label && confirm === conv.confirm) return conv;
    conversionsChanged = true;
    return { ...conv, label: label || conv.label, confirm };
  });

  let stateMachineChanged = false;
  let nextStateMachine = collection.state_machine;
  if (collection.state_machine) {
    const nextTransitions = collection.state_machine.transitions.map((tr) => {
      const label = tr.labels?.[locale];
      const confirm = localizeConfirm(tr.confirm, locale);
      if (!label && confirm === tr.confirm) return tr;
      stateMachineChanged = true;
      return { ...tr, ...(label ? { label } : {}), confirm };
    });
    if (stateMachineChanged) {
      nextStateMachine = { ...collection.state_machine, transitions: nextTransitions };
    }
  }

  if (
    !nextLabel &&
    !nextDescription &&
    !fieldsChanged &&
    !viewsChanged &&
    !actionsChanged &&
    !bulkActionsChanged &&
    !conversionsChanged &&
    !stateMachineChanged
  ) {
    return collection;
  }
  return {
    ...collection,
    label: nextLabel || collection.label,
    description: nextDescription || collection.description,
    fields: fieldsChanged ? nextFields! : collection.fields,
    ...(viewsChanged ? { views: nextViews } : {}),
    ...(actionsChanged ? { actions: nextActions } : {}),
    ...(bulkActionsChanged ? { bulk_actions: nextBulkActions } : {}),
    ...(conversionsChanged ? { conversions: nextConversions } : {}),
    ...(stateMachineChanged ? { state_machine: nextStateMachine } : {}),
  };
}

function localizeSidebarGroups(groups: AdminAppSidebarGroup[] | undefined, locale: string): AdminAppSidebarGroup[] | undefined {
  if (!groups?.length) return groups;
  return groups.map((g) => ({
    ...g,
    label: g.labels?.[locale] || g.label,
    items: (g.items || []).map((it) => ({
      ...it,
      label: it.labels?.[locale] || it.label,
    })),
  }));
}

/** Localizes sidebar groups, workspaces, and dashboard summaries for the active admin language. */
export function localizeAppShell(shell: AdminAppShell | null | undefined, locale: string): AdminAppShell | null {
  if (!shell) return null;
  return {
    ...shell,
    sidebar_groups: localizeSidebarGroups(shell.sidebar_groups, locale),
    workspaces: shell.workspaces?.map((ws) => ({
      ...ws,
      label: ws.labels?.[locale] || ws.label,
      sidebar_groups: localizeSidebarGroups(ws.sidebar_groups, locale),
    })),
    dashboards: shell.dashboards?.map((d) => ({
      ...d,
      title: d.titles?.[locale] || d.title,
      description: d.descriptions?.[locale] || d.description,
    })),
  };
}

class SchemaState {
  schema = $state<AdminSchema | null>(null);
  isLoading = $state(false);
  error = $state<string | null>(null);

  // Derived once per schema/language change, so callers keep stable object identities.
  readonly resources: Collection[] = $derived(
    (this.schema?.resources || []).map((collection) => localizeCollection(collection, i18n.locale))
  );

  readonly appShell: AdminAppShell | null = $derived(
    localizeAppShell(this.schema?.app_shell, i18n.locale)
  );

  get collections(): Collection[] {
    return this.resources.filter(r => r.source === 'content_type' || !r.source);
  }

  get modules(): Record<string, boolean> {
    return this.schema?.modules || {};
  }

  get locales(): string[] {
    return this.schema?.locales?.all || ['en'];
  }

  get defaultLocale(): string {
    return this.schema?.locales?.default || 'en';
  }

  get platform(): boolean {
    return Boolean(this.schema?.platform);
  }

  get siteUrl(): string {
    return this.schema?.site_url || '';
  }

  get externalStorefront(): boolean {
    return Boolean(this.schema?.external_storefront);
  }

  getCollection(id: string): Collection | undefined {
    return this.resources.find(r => r.id === id);
  }

  private inflight: Promise<void> | null = null;

  /** Concurrent callers (sign-in and the app shell both ask right after login) share one request. */
  loadSchema(force = false): Promise<void> {
    if (this.inflight) return this.inflight;
    if (this.schema && !this.error && !force) return Promise.resolve();
    this.inflight = this.fetchSchema().finally(() => {
      this.inflight = null;
    });
    return this.inflight;
  }

  private async fetchSchema(): Promise<void> {
    this.isLoading = true;
    this.error = null;
    try {
      const res = await api.get<ApiResponse<AdminSchema>>('/api/v1/admin/schema');
      if (res && res.data) {
        this.schema = res.data;
      }
    } catch (err: any) {
      this.error = err.message || 'Failed to load admin schema';
      console.error('Schema load error:', err);
    } finally {
      this.isLoading = false;
    }
  }
}

export const schema = new SchemaState();

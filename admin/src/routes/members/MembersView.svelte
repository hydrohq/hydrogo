<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';
  import { onMount } from 'svelte';
  import { api, formatApiClientError } from '$lib/api/client';
  import type { ApiResponse } from '$lib/api/types';
  import Button from '$lib/components/ui/Button.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Modal from '$lib/components/ui/Modal.svelte';
  import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';

  interface Member {
    id: string;
    email: string;
    active: boolean;
    email_verified_at?: string;
    created_at: string;
    last_login_at?: string;
  }

  let members = $state<Member[]>([]);
  let loading = $state(true);
  let search = $state('');
  let statusFilter = $state('all');
  let selectedMember = $state<Member | null>(null);
  let detailOpen = $state(false);
  let createOpen = $state(false);
  let actionLoading = $state(false);
  let revokeConfirmOpen = $state(false);
  let deleteConfirmOpen = $state(false);
  let toggleTarget = $state<Member | null>(null);
  let feedbackMessage = $state<{ type: 'success' | 'error'; text: string } | null>(null);

  let editEmail = $state('');
  let editPassword = $state('');
  let newMemberEmail = $state('');
  let newMemberPassword = $state('');
  let newMemberVerified = $state(true);
  let createError = $state('');

  const filteredMembers = $derived.by(() => {
    let list = members;
    if (statusFilter === 'active') {
      list = list.filter((m) => m.active);
    } else if (statusFilter === 'inactive') {
      list = list.filter((m) => !m.active);
    } else if (statusFilter === 'verified') {
      list = list.filter((m) => !!m.email_verified_at);
    } else if (statusFilter === 'unverified') {
      list = list.filter((m) => !m.email_verified_at);
    }
    if (search.trim()) {
      const q = search.toLowerCase();
      list = list.filter((m) => m.email.toLowerCase().includes(q));
    }
    return list;
  });

  async function loadMembers() {
    loading = true;
    try {
      const res = await api.get<ApiResponse<Member[]>>('/api/v1/admin/members', {
        params: {
          limit: 100,
        },
      });
      if (res && res.data) {
        members = Array.isArray(res.data) ? res.data : [];
      }
    } catch (e) {
      feedbackMessage = { type: 'error', text: formatApiClientError(e, t('api.error.requestFailed')) };
      members = [];
    } finally {
      loading = false;
    }
  }

  function toggleActive(member: Member, e: MouseEvent) {
    e.stopPropagation();
    toggleTarget = member;
  }

  async function confirmToggleActive() {
    if (!toggleTarget) return;
    const member = toggleTarget;
    actionLoading = true;
    try {
      await api.patch(`/api/v1/admin/members/${member.id}`, { active: !member.active });
      member.active = !member.active;
      toggleTarget = null;
    } catch (err: any) {
      feedbackMessage = { type: 'error', text: formatApiClientError(err, t('api.error.requestFailed')) };
    } finally {
      actionLoading = false;
    }
  }

  async function verifyEmail() {
    if (!selectedMember) return;
    actionLoading = true;
    feedbackMessage = null;
    try {
      await api.post(`/api/v1/admin/members/${selectedMember.id}/verify-email`);
      selectedMember.email_verified_at = new Date().toISOString();
      await loadMembers();
      feedbackMessage = { type: 'success', text: t('members.verifyDone') };
    } catch (err: any) {
      feedbackMessage = { type: 'error', text: err?.message || t('members.verifyFailed') };
    } finally {
      actionLoading = false;
    }
  }

  function openMemberDetail(m: Member) {
    selectedMember = m;
    editEmail = m.email;
    editPassword = '';
    feedbackMessage = null;
    detailOpen = true;
  }

  async function saveMemberEmail() {
    if (!selectedMember || !editEmail.trim()) return;
    actionLoading = true;
    feedbackMessage = null;
    try {
      await api.patch(`/api/v1/admin/members/${selectedMember.id}`, { email: editEmail.trim() });
      selectedMember.email = editEmail.trim();
      await loadMembers();
      feedbackMessage = { type: 'success', text: t('members.emailUpdated') };
    } catch (err: any) {
      feedbackMessage = { type: 'error', text: err?.message || t('members.emailUpdateFailed') };
    } finally {
      actionLoading = false;
    }
  }

  async function saveMemberPassword() {
    if (!selectedMember || !editPassword.trim()) return;
    actionLoading = true;
    feedbackMessage = null;
    try {
      await api.patch(`/api/v1/admin/members/${selectedMember.id}`, { password: editPassword.trim() });
      editPassword = '';
      feedbackMessage = { type: 'success', text: t('members.passwordUpdated') };
    } catch (err: any) {
      feedbackMessage = { type: 'error', text: err?.message || t('members.passwordUpdateFailed') };
    } finally {
      actionLoading = false;
    }
  }

  async function confirmDeleteMember() {
    if (!selectedMember) return;
    actionLoading = true;
    feedbackMessage = null;
    try {
      await api.delete(`/api/v1/admin/members/${selectedMember.id}`);
      deleteConfirmOpen = false;
      detailOpen = false;
      selectedMember = null;
      await loadMembers();
    } catch (err: any) {
      feedbackMessage = { type: 'error', text: err?.message || t('members.deleteFailed') };
    } finally {
      actionLoading = false;
    }
  }

  async function submitCreateMember(e: Event) {
    e.preventDefault();
    if (!newMemberEmail.trim() || !newMemberPassword.trim()) return;
    actionLoading = true;
    createError = '';
    try {
      await api.post('/api/v1/admin/members', {
        email: newMemberEmail.trim(),
        password: newMemberPassword.trim(),
        active: true,
        email_verified: newMemberVerified,
      });
      createOpen = false;
      newMemberEmail = '';
      newMemberPassword = '';
      await loadMembers();
    } catch (err: any) {
      createError = err?.message || t('members.createFailed');
    } finally {
      actionLoading = false;
    }
  }

  async function confirmRevokeSessions() {
    if (!selectedMember) return;
    actionLoading = true;
    feedbackMessage = null;
    try {
      await api.post(`/api/v1/admin/members/${selectedMember.id}/sessions/revoke-all`);
      revokeConfirmOpen = false;
      feedbackMessage = { type: 'success', text: t('members.revokeDone') };
    } catch (err: any) {
      feedbackMessage = { type: 'error', text: err?.message || t('members.revokeFailed') };
    } finally {
      actionLoading = false;
    }
  }

  function filterLabel(filter: string): string {
    switch (filter) {
      case 'active': return t('common.active');
      case 'inactive': return t('members.filter.inactive');
      case 'verified': return t('members.filter.verified');
      case 'unverified': return t('members.verification.unverified');
      default: return t('common.all');
    }
  }

  onMount(() => {
    loadMembers();
  });
</script>

<ConfirmDialog
  open={revokeConfirmOpen}
  title={t('members.revokeTitle')}
  description={t('members.revokeDescription', { email: selectedMember?.email ?? '' })}
  confirmLabel={t('members.revokeConfirm')}
  variant="destructive"
  loading={actionLoading}
  onconfirm={confirmRevokeSessions}
  oncancel={() => { if (!actionLoading) revokeConfirmOpen = false; }}
/>

<ConfirmDialog
  open={deleteConfirmOpen}
  title={t('members.deleteTitle')}
  description={t('members.deleteDesc', { email: selectedMember?.email ?? '' })}
  confirmLabel={t('members.deleteConfirm')}
  variant="destructive"
  loading={actionLoading}
  onconfirm={confirmDeleteMember}
  oncancel={() => { if (!actionLoading) deleteConfirmOpen = false; }}
/>

<ConfirmDialog
  open={toggleTarget !== null}
  title={toggleTarget?.active ? t('members.confirm.disableTitle') : t('members.confirm.enableTitle')}
  description={toggleTarget?.active
    ? t('members.confirm.disableDesc', { email: toggleTarget?.email ?? '' })
    : t('members.confirm.enableDesc', { email: toggleTarget?.email ?? '' })}
  confirmLabel={toggleTarget?.active ? t('members.disable') : t('members.enable')}
  variant={toggleTarget?.active ? 'destructive' : 'primary'}
  loading={actionLoading}
  onconfirm={confirmToggleActive}
  oncancel={() => { if (!actionLoading) toggleTarget = null; }}
/>

<!-- Create Member Modal -->
<Modal
  open={createOpen}
  title={t('members.createTitle')}
  description={t('members.createDesc')}
  onclose={() => { createOpen = false; }}
>
  <form onsubmit={submitCreateMember} class="space-y-4">
    {#if createError}
      <div class="p-3 rounded-lg text-xs bg-destructive/10 border border-destructive/20 text-destructive">
        {createError}
      </div>
    {/if}
    <div class="space-y-1.5">
      <label class="text-xs font-medium text-foreground" for="new-member-email">{t('members.emailLabel')}</label>
      <input
        id="new-member-email"
        type="email"
        required
        placeholder={t('members.emailPlaceholder')}
        bind:value={newMemberEmail}
        class="h-9 w-full rounded-md border border-input bg-background px-3 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
      />
    </div>
    <div class="space-y-1.5">
      <label class="text-xs font-medium text-foreground" for="new-member-password">{t('members.passwordLabel')}</label>
      <input
        id="new-member-password"
        type="text"
        required
        minlength="6"
        placeholder={t('members.passwordPlaceholder')}
        bind:value={newMemberPassword}
        class="h-9 w-full rounded-md border border-input bg-background px-3 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
      />
    </div>
    <label class="flex items-center gap-2 text-xs text-foreground cursor-pointer">
      <input type="checkbox" bind:checked={newMemberVerified} class="rounded border-input" />
      <span>{t('members.markVerifiedOnCreate')}</span>
    </label>
    <div class="flex justify-end gap-2 pt-2">
      <Button variant="secondary" size="sm" onclick={() => { createOpen = false; }}>{t('common.cancel')}</Button>
      <Button type="submit" variant="primary" size="sm" loading={actionLoading}>{t('members.createSubmit')}</Button>
    </div>
  </form>
</Modal>

<!-- Member Detail Modal -->
<Modal
  open={detailOpen}
  title={selectedMember?.email || t('members.detail')}
  description={`ID: ${selectedMember?.id || ''}`}
  onclose={() => { detailOpen = false; }}
>
  {#if selectedMember}
    <div class="space-y-4">
      {#if feedbackMessage}
        <div class="p-3 rounded-lg text-xs {feedbackMessage.type === 'success' ? 'bg-emerald-500/10 border border-emerald-500/20 text-emerald-500' : 'bg-destructive/10 border border-destructive/20 text-destructive'} flex items-center justify-between">
          <span>{feedbackMessage.text}</span>
          <button type="button" class="hover:underline cursor-pointer" onclick={() => { feedbackMessage = null; }}>{t('common.dismiss')}</button>
        </div>
      {/if}

      <div class="p-4 rounded-lg bg-muted/50 border border-border space-y-2.5 text-xs">
        <div class="flex justify-between items-center">
          <span class="text-muted-foreground font-medium">{t('members.status')}</span>
          <Badge variant={selectedMember.active ? 'success' : 'destructive'} size="sm">
            {selectedMember.active ? t('common.active') : t('common.disabled')}
          </Badge>
        </div>
        <div class="flex justify-between items-center">
          <span class="text-muted-foreground font-medium">{t('members.emailVerification')}</span>
          {#if selectedMember.email_verified_at}
            <span class="text-emerald-500 font-medium">{t('members.verifiedOn', { date: new Date(selectedMember.email_verified_at).toLocaleDateString() })}</span>
          {:else}
            <span class="text-amber-500 font-medium">{t('members.verification.unverified')}</span>
          {/if}
        </div>
        <div class="flex justify-between items-center">
          <span class="text-muted-foreground font-medium">{t('members.since')}</span>
          <span class="text-foreground">{new Date(selectedMember.created_at).toLocaleDateString()}</span>
        </div>
      </div>

      <!-- Direct Email Change -->
      <div class="p-3.5 rounded-lg border border-border bg-card space-y-2">
        <label class="block text-xs font-medium text-foreground" for="admin-member-email">{t('members.changeEmailLabel')}</label>
        <div class="flex gap-2">
          <input
            id="admin-member-email"
            type="email"
            bind:value={editEmail}
            placeholder={t('members.changeEmailPlaceholder')}
            class="h-8 flex-1 rounded-md border border-input bg-background px-2.5 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
          />
          <Button variant="outline" size="sm" loading={actionLoading} onclick={saveMemberEmail}>
            {t('members.updateBtn')}
          </Button>
        </div>
      </div>

      <!-- Direct Password Reset -->
      <div class="p-3.5 rounded-lg border border-border bg-card space-y-2">
        <label class="block text-xs font-medium text-foreground" for="admin-member-password">{t('members.newPasswordLabel')}</label>
        <div class="flex gap-2">
          <input
            id="admin-member-password"
            type="text"
            bind:value={editPassword}
            placeholder={t('members.newPasswordPlaceholder')}
            class="h-8 flex-1 rounded-md border border-input bg-background px-2.5 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
          />
          <Button variant="outline" size="sm" loading={actionLoading} onclick={saveMemberPassword}>
            {t('members.savePasswordBtn')}
          </Button>
        </div>
      </div>

      <div class="space-y-2 pt-2 border-t border-border">
        {#if !selectedMember.email_verified_at}
          <Button
            variant="outline"
            size="sm"
            class="w-full"
            loading={actionLoading}
            onclick={verifyEmail}
          >
            {t('members.markVerified')}
          </Button>
        {/if}
        <Button
          variant="outline"
          size="sm"
          class="w-full"
          loading={actionLoading}
          onclick={() => { revokeConfirmOpen = true; }}
        >
          {t('members.revokeAll')}
        </Button>
        <Button
          variant="danger"
          size="sm"
          class="w-full"
          loading={actionLoading}
          onclick={() => { deleteConfirmOpen = true; }}
        >
          {t('members.deletePermanent')}
        </Button>
      </div>
    </div>
  {/if}
  {#snippet footer()}
    <Button variant="secondary" size="sm" onclick={() => { detailOpen = false; }}>{t('common.close')}</Button>
  {/snippet}
</Modal>

<div class="flex flex-1 flex-col">
  <div class="@container/main flex flex-1 flex-col gap-2">
    <div class="flex flex-col gap-4 md:gap-6">
      <!-- Toolbar (exact shadcn Tabs + Search + CTA layout) -->
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <!-- Segmented Status Tabs -->
        <div class="inline-flex h-9 items-center justify-center rounded-lg bg-muted p-1 text-muted-foreground overflow-x-auto max-w-full">
          {#each ['all', 'active', 'inactive', 'verified', 'unverified'] as filter}
            <button
              type="button"
              class="inline-flex items-center justify-center whitespace-nowrap rounded-md px-3 py-1 text-xs font-medium ring-offset-background transition-all cursor-pointer capitalize {statusFilter === filter ? 'bg-background text-foreground shadow-xs' : 'hover:bg-background/50 hover:text-foreground'}"
              onclick={() => { statusFilter = filter; }}
            >
              {filterLabel(filter)}
            </button>
          {/each}
        </div>

        <!-- Search & Export CTA -->
        <div class="flex items-center gap-2">
          <div class="relative w-48 sm:w-64">
            <svg class="absolute left-2.5 top-2.5 size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <circle cx="11" cy="11" r="8"></circle>
              <line x1="21" y1="21" x2="16.65" y2="16.65"></line>
            </svg>
            <input
              type="search"
              placeholder={t('members.search')}
              bind:value={search}
              class="h-8 w-full rounded-md border border-input bg-background pl-8 pr-3 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring shadow-xs"
            />
          </div>

          <a
            href="/api/v1/admin/members/export?format=csv"
            download="members.csv"
            class="inline-flex items-center gap-1.5 h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground transition-colors cursor-pointer shrink-0 shadow-xs"
          >
            <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"></path>
              <polyline points="7 10 12 15 17 10"></polyline>
              <line x1="12" y1="15" x2="12" y2="3"></line>
            </svg>
            <span>{t('members.export')}</span>
          </a>

          <button
            type="button"
            onclick={() => { createError = ''; newMemberEmail = ''; newMemberPassword = ''; createOpen = true; }}
            class="inline-flex items-center gap-1.5 h-8 px-3 rounded-md bg-primary text-primary-foreground hover:opacity-90 text-xs font-medium transition-opacity cursor-pointer shrink-0 shadow-xs"
          >
            <span>{t('members.newBtn')}</span>
          </button>
        </div>
      </div>

      <!-- Table Container -->
      <div class="">
        <div class="overflow-hidden rounded-xl border border-border bg-card shadow-xs">
          {#if loading}
            <div class="p-12 text-center text-xs text-muted-foreground">
              {t('members.loading')}
            </div>
          {:else if filteredMembers.length === 0}
            <div class="p-12 text-center text-xs text-muted-foreground">
              {t('members.empty')}
            </div>
          {:else}
            <div class="overflow-x-auto">
              <table class="w-full text-left text-sm text-foreground caption-bottom">
                <thead class="sticky top-0 z-10 bg-muted/50 border-b border-border text-xs text-muted-foreground font-medium">
                  <tr>
                    <th class="h-10 px-4 font-medium">{t('common.email')}</th>
                    <th class="h-10 px-4 font-medium">{t('common.status')}</th>
                    <th class="h-10 px-4 font-medium">{t('members.col.verification')}</th>
                    <th class="h-10 px-4 font-medium">{t('members.col.joined')}</th>
                    <th class="h-10 px-4 font-medium text-right whitespace-nowrap">{t('common.actions')}</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-border">
                  {#each filteredMembers as m (m.id)}
                    <tr
                      class="hover:bg-muted/50 transition-colors cursor-pointer"
                      onclick={() => openMemberDetail(m)}
                    >
                      <td class="px-4 py-3 font-medium text-foreground">
                        {m.email}
                      </td>
                      <td class="px-4 py-3">
                        <Badge variant={m.active ? 'success' : 'destructive'} size="sm">
                          {m.active ? t('common.active') : t('common.disabled')}
                        </Badge>
                      </td>
                      <td class="px-4 py-3">
                        {#if m.email_verified_at}
                          <span class="text-xs text-emerald-500 font-medium">{t('members.verifiedShort')}</span>
                        {:else}
                          <span class="text-xs text-amber-500 font-medium">{t('members.verification.unverified')}</span>
                        {/if}
                      </td>
                      <td class="px-4 py-3 text-xs text-muted-foreground">
                        {new Date(m.created_at).toLocaleDateString()}
                      </td>
                      <td class="px-4 py-3 text-right whitespace-nowrap">
                        <button
                          type="button"
                          class="inline-flex h-7 min-w-[7.75rem] items-center justify-center whitespace-nowrap rounded-full border px-3 text-xs font-medium transition-colors cursor-pointer {m.active ? 'border-border/80 bg-card text-muted-foreground hover:border-destructive/40 hover:bg-destructive/10 hover:text-destructive' : 'border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 hover:bg-emerald-500/20'}"
                          onclick={(e) => toggleActive(m, e)}
                        >
                          {m.active ? t('members.disable') : t('members.enable')}
                        </button>
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>

            <!-- Footer Pagination / Stats -->
            <div class="flex items-center justify-between px-4 py-3 border-t border-border text-xs text-muted-foreground">
              <span>{t('members.showing', { shown: filteredMembers.length, total: members.length })}</span>
            </div>
          {/if}
        </div>
      </div>
    </div>
  </div>
</div>
